//go:build linux

package driver

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/mock"
)

func (s *driverTestSuite) Test_mounter_IsAttached() {
	testSource := "test-source"
	testEvalSymlinkErr := errors.New("eval sym link err")
	testReadFileErr := errors.New("read file err")

	_ = testEvalSymlinkErr
	type readFileResult struct {
		content []byte
		err     error
	}

	type evalSymlinksResult struct {
		path string
		err  error
	}

	tests := []struct {
		name         string
		readFile     *readFileResult
		evalSymlinks *evalSymlinksResult
		errorMsg     string
	}{
		{
			name: "could not evaluate the symbolic link",
			readFile: &readFileResult{
				content: nil,
				err:     testReadFileErr,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "",
				err:  testEvalSymlinkErr,
			},
			errorMsg: fmt.Sprintf("error evaluating the symbolic link %q: %s", testSource, testEvalSymlinkErr),
		},
		{
			name: "error reading the device state file",
			readFile: &readFileResult{
				content: nil,
				err:     testReadFileErr,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "/dev/sda",
				err:  nil,
			},
			errorMsg: fmt.Sprintf("error reading the device state file \"/sys/class/block/sda/device/state\": %s", testReadFileErr),
		},
		{
			name:     "error device name is empty",
			readFile: nil,
			evalSymlinks: &evalSymlinksResult{
				path: "/",
				err:  nil,
			},
			errorMsg: "error device name is empty for path /",
		},
		{
			name: "state file content does not indicate a running state",
			readFile: &readFileResult{
				content: []byte("not-running"),
				err:     nil,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "/dev/sda",
				err:  nil,
			},
			errorMsg: fmt.Sprintf("error comparing the state file content, expected: %s, got: %s", runningState, "not-running"),
		},
		{
			name: "state file content ends with a newline and does not indicate a running state",
			readFile: &readFileResult{
				content: []byte("offline\n"),
				err:     nil,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "/dev/sda",
				err:  nil,
			},
			errorMsg: fmt.Sprintf("error comparing the state file content, expected: %s, got: %s", runningState, "offline"),
		},
		{
			name: "state file content as read from sysfs, with a newline, indicates a running state",
			readFile: &readFileResult{
				content: []byte(runningState + "\n"),
				err:     nil,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "/dev/sda",
				err:  nil,
			},
			errorMsg: "",
		},
		{
			name: "state file content indicates a running state",
			readFile: &readFileResult{
				content: []byte(runningState),
				err:     nil,
			},
			evalSymlinks: &evalSymlinksResult{
				path: "/dev/sda",
				err:  nil,
			},
			errorMsg: "",
		},
	}
	for _, test := range tests {
		s.Run(test.name, func() {

			ttAv := NewMockAttachmentValidator(s.T())

			if test.evalSymlinks != nil {
				ttAv.EXPECT().evalSymlinks(testSource).
					Return(test.evalSymlinks.path, test.evalSymlinks.err)
			}

			if test.readFile != nil && test.evalSymlinks.err == nil {
				ttAv.EXPECT().readFile(mock.Anything).
					Return(test.readFile.content, test.readFile.err)
			}

			m := &mounter{
				log:                 logrus.NewEntry(logrus.New()),
				attachmentValidator: ttAv,
			}

			err := m.IsAttached(testSource)

			if test.errorMsg != "" {
				s.Require().ErrorContains(err, test.errorMsg)
			} else {
				s.Require().NoError(err, "should not received an error")
			}
		})
	}
}

func (s *driverTestSuite) Test_formatArgs() {
	tests := []struct {
		name     string
		source   string
		fsType   string
		want     []string
		errorMsg string
	}{
		{name: "ext4 forces", source: "/dev/sdb", fsType: "ext4", want: []string{"-F", "/dev/sdb"}},
		{name: "ext3 forces", source: "/dev/sdb", fsType: "ext3", want: []string{"-F", "/dev/sdb"}},
		{name: "xfs pins format to node kernel", source: "/dev/sdb", fsType: "xfs", want: []string{"-c", "options=/usr/share/xfsprogs/mkfs/lts_5.15.conf", "/dev/sdb"}},
		{name: "other fs takes source only", source: "/dev/sdb", fsType: "btrfs", want: []string{"/dev/sdb"}},
		{name: "no fs type", source: "/dev/sdb", errorMsg: "fs type is not specified for formatting the volume"},
		{name: "no source", fsType: "xfs", errorMsg: "source is not specified for formatting the volume"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got, err := formatArgs(tt.source, tt.fsType)
			if tt.errorMsg != "" {
				s.Require().EqualError(err, tt.errorMsg)
				s.Nil(got)

				return
			}

			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

// fakeCommands replaces runCommand for the test, records each command line,
// and fails the commands that fail returns true for.
func (s *driverTestSuite) fakeCommands(fail func(cmd string) bool) *[]string {

	var ran []string
	saved := runCommand

	runCommand = func(cmd string, args ...string) ([]byte, error) {
		line := strings.Join(append([]string{cmd}, args...), " ")
		ran = append(ran, line)

		if fail != nil && fail(line) {
			return []byte("failed"), errors.New("exit status 32")
		}

		return nil, nil
	}

	s.T().Cleanup(func() { runCommand = saved })

	return &ran
}

func testMounter() *mounter {
	logger := logrus.New()
	logger.Out = io.Discard
	return &mounter{log: logger.WithField("test", true)}
}

func (s *driverTestSuite) TestMountReadOnlyBindIsRemounted() {

	for name, fsType := range map[string]string{"filesystem": "ext4", "block": ""} {
		s.Run(name, func() {
			ran := s.fakeCommands(nil)
			target := filepath.Join(s.T().TempDir(), "target")

			err := testMounter().Mount("/staging", target, fsType, "bind", "ro")

			s.Require().NoError(err)

			first := "mount -o bind /staging " + target
			if fsType != "" {
				first = "mount -t ext4 -o bind /staging " + target
			}

			s.Require().Equal([]string{first, "mount -o remount,bind,ro " + target}, *ran)
		})
	}
}

func (s *driverTestSuite) TestMountWritableBindIsNotRemounted() {

	ran := s.fakeCommands(nil)
	target := filepath.Join(s.T().TempDir(), "target")

	s.Require().NoError(testMounter().Mount("/staging", target, "ext4", "bind"))

	s.Require().Equal([]string{"mount -t ext4 -o bind /staging " + target}, *ran)
}

func (s *driverTestSuite) TestMountReadOnlyNotBindIsLeftToMount() {

	// mount makes a mount read-only itself when it isn't a bind
	ran := s.fakeCommands(nil)
	target := filepath.Join(s.T().TempDir(), "target")

	s.Require().NoError(testMounter().Mount("/dev/sdb", target, "ext4", "ro"))

	s.Require().Equal([]string{"mount -t ext4 -o ro /dev/sdb " + target}, *ran)
}

func (s *driverTestSuite) TestMountReadOnlyBindUnmountsIfRemountFails() {

	ran := s.fakeCommands(func(line string) bool { return strings.Contains(line, "remount") })
	target := filepath.Join(s.T().TempDir(), "target")

	err := testMounter().Mount("/staging", target, "ext4", "bind", "ro")

	s.Require().ErrorContains(err, "remounting read-only failed")
	s.Require().Equal("umount "+target, (*ran)[len(*ran)-1], "a writable bind must not be left")
}

func (s *driverTestSuite) Test_mounter_RescanDevice() {

	const device = "/dev/disk/by-id/scsi-360022480d8f8b853b238842c2cd44861"

	tests := []struct {
		name      string
		linkErr   error
		writeErr  error
		errorMsg  string
		wantWrite bool
	}{
		{name: "rescans the disk", wantWrite: true},
		{name: "link not found", linkErr: errors.New("no such file"), errorMsg: "error evaluating the symbolic link"},
		{name: "write fails", writeErr: errors.New("permission denied"), errorMsg: "error rescanning the device", wantWrite: true},
	}

	for _, test := range tests {
		s.Run(test.name, func() {

			av := NewMockAttachmentValidator(s.T())
			av.EXPECT().evalSymlinks(device).Return("/dev/sdb", test.linkErr)

			if test.wantWrite {
				av.EXPECT().writeFile("/sys/class/block/sdb/device/rescan", []byte("1")).Return(test.writeErr)
			}

			m := &mounter{
				log:                 logrus.NewEntry(logrus.New()),
				attachmentValidator: av,
			}

			err := m.RescanDevice(device)

			if test.errorMsg != "" {
				s.Require().ErrorContains(err, test.errorMsg)
			} else {
				s.Require().NoError(err)
			}
		})
	}
}
