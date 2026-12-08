//go:build windows

package controller

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

const fixedName = "pvc-fixed"

var fixedOptions = rest.VolumeOptions{Fixed: true, LogicalSectorSize: 4096}

// fixedSetup gives the server its own PV store, and makes fixed disks by
// writing a file, recording the paths they are made at.
func (s *ControllerTestSuite) fixedSetup() (made chan string) {

	s.server.PVStore = s.T().TempDir()
	made = make(chan string, 1)

	s.server.newFixedDisk = func(_ context.Context, path string, _ int64, options rest.VolumeOptions) error {
		s.Equal(fixedOptions, options)
		made <- path
		return os.WriteFile(path, []byte("fixed"), 0o600)
	}

	return made
}

// fixedDisk returns a fixed disk of 1 GiB in the server's store.
func (s *ControllerTestSuite) fixedDisk() *models.GetVHDResponse {

	id := strings.ToUpper(uuid.NewString())

	return &models.GetVHDResponse{
		Path:              filepath.Join(s.server.PVStore, copyFileName(fixedName, id)),
		Name:              fixedName,
		Size:              1 << 30,
		DiskIdentifier:    id,
		VhdType:           models.VhdTypeFixed,
		LogicalSectorSize: 4096,
	}
}

func (s *ControllerTestSuite) TestCreateFixedVolumeInBackground() {

	made := s.fixedSetup()
	disk := s.fixedDisk()

	s.expectDiskNotFound()
	s.expectMain("Confirm-PVCapacity", "")
	// After the disk is made, its ID is read from the file
	s.expectMain("Get-PVDisk", s.JSON(disk))

	_, err := s.server.CreateVolume(fixedName, disk.Size, fixedOptions, rest.VolumeSource{})

	s.requireCode(codes.Aborted, err)
	jobID := s.server.volumeJobs[fixedName]
	s.waitForCopy(jobID, filecopy.Done)

	tmp := <-made
	s.Require().Equal(filepath.Join(s.server.copyingVolumes(), copyFileName(fixedName, jobID)), tmp)
	s.Require().NoFileExists(tmp)
	s.Require().FileExists(disk.Path)

	// Called again once done: the volume is found by name
	s.expectMain("Get-PVDisk", s.JSON(disk))

	resp, err := s.server.CreateVolume(fixedName, disk.Size, fixedOptions, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(disk.DiskIdentifier, resp.ID)
	s.Require().Empty(s.server.volumeJobs)
}

func (s *ControllerTestSuite) TestCreateFixedVolumeWhileMakingMakesNoCalls() {

	s.server.PVStore = s.T().TempDir()
	release := make(chan struct{})
	started := make(chan struct{})
	s.server.newFixedDisk = func(ctx context.Context, _ string, _ int64, _ rest.VolumeOptions) error {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return errors.New("test ended")
	}
	defer close(release)

	s.expectDiskNotFound()
	s.expectMain("Confirm-PVCapacity", "")

	_, err := s.server.CreateVolume(fixedName, 1<<30, fixedOptions, rest.VolumeSource{})
	s.requireCode(codes.Aborted, err)
	<-started

	// No more shell calls are expected
	_, err = s.server.CreateVolume(fixedName, 1<<30, fixedOptions, rest.VolumeSource{})

	s.requireCode(codes.Aborted, err)
}

func (s *ControllerTestSuite) TestCreateFixedVolumeFailureIsReportedOnce() {

	s.server.PVStore = s.T().TempDir()
	s.server.newFixedDisk = func(context.Context, string, int64, rest.VolumeOptions) error {
		return errors.New("New-VHD -Fixed failed: disk full")
	}

	s.expectDiskNotFound()
	s.expectMain("Confirm-PVCapacity", "")

	_, err := s.server.CreateVolume(fixedName, 1<<30, fixedOptions, rest.VolumeSource{})
	s.requireCode(codes.Aborted, err)
	s.waitForCopy(s.server.volumeJobs[fixedName], filecopy.Failed)

	_, err = s.server.CreateVolume(fixedName, 1<<30, fixedOptions, rest.VolumeSource{})

	s.requireCode(codes.Internal, err)
	s.Require().ErrorContains(err, "disk full")
	s.Require().Empty(s.server.volumeJobs)
}

func (s *ControllerTestSuite) TestCreateFixedVolumeRemovesLeftover() {

	s.fixedSetup()
	leftover := filepath.Join(s.server.copyingVolumes(), copyFileName(fixedName, uuid.NewString()))
	s.Require().NoError(os.MkdirAll(s.server.copyingVolumes(), dirMode))
	s.Require().NoError(os.WriteFile(leftover, []byte("partial"), 0o600))

	s.expectDiskNotFound()
	s.expectMain("Confirm-PVCapacity", "")
	s.expectMain("Get-PVDisk", s.JSON(s.fixedDisk()))

	_, err := s.server.CreateVolume(fixedName, 1<<30, fixedOptions, rest.VolumeSource{})

	s.requireCode(codes.Aborted, err)
	s.Require().NoFileExists(leftover)
	s.waitForCopy(s.server.volumeJobs[fixedName], filecopy.Done)
}

func (s *ControllerTestSuite) TestCreateFixedVolumeWhenDynamicExists() {

	s.server.PVStore = s.T().TempDir()
	disk := s.fixedDisk()
	disk.VhdType = 3

	s.expectMain("Get-PVDisk", s.JSON(disk))

	_, err := s.server.CreateVolume(fixedName, disk.Size, fixedOptions, rest.VolumeSource{})

	s.requireCode(codes.AlreadyExists, err)
}

func (s *ControllerTestSuite) TestExpandFixedVolumeIsRefused() {

	s.server.PVStore = s.T().TempDir()
	disk := s.fixedDisk()

	s.expectMain("Get-PVDisk", s.JSON(disk))

	_, err := s.server.ExpandVolume(disk.DiskIdentifier, 2<<30)

	s.requireCode(codes.FailedPrecondition, err)
}

func (s *ControllerTestSuite) TestFixedDiskScript() {

	script, err := fixedDiskScript(`D:\pvstore\.copying\volumes\pvc-1;x.vhdx`, 1<<30, rest.VolumeOptions{Fixed: true, LogicalSectorSize: 4096, PhysicalSectorSize: 4096})
	s.Require().NoError(err)

	s.Require().True(strings.HasPrefix(script, "$ErrorActionPreference = 'Stop'; New-VHD "), script)
	s.Require().True(strings.HasSuffix(script, " | Out-Null"), script)

	for _, want := range []string{
		` -Path 'D:\pvstore\.copying\volumes\pvc-1;x.vhdx'`,
		" -Fixed",
		" -SizeBytes 1073741824",
		" -LogicalSectorSizeBytes 4096",
		" -PhysicalSectorSizeBytes 4096",
	} {
		s.Require().Contains(script, want)
	}

	s.Require().NotContains(script, "BlockSize")
	s.Require().NotContains(script, "-Dynamic")
}

func (s *ControllerTestSuite) TestEncodeCommand() {

	script := "New-VHD -Path 'D:\\pv;é.vhdx'"

	b, err := base64.StdEncoding.DecodeString(encodeCommand(script))
	s.Require().NoError(err)
	s.Require().Len(b, 2*len(utf16.Encode([]rune(script))))

	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}

	s.Require().Equal(script, string(utf16.Decode(units)))
}
