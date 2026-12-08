//go:build linux

/*
Copyright 2022 DigitalOcean

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Modified by firefycons, based on https://github.com/digitalocean/csi-digitalocean/blob/master/driver/controller.go
// Mostly unchanged other than linter fixes.

package driver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/sirupsen/logrus"
	"golang.org/x/sys/unix"
	"k8s.io/mount-utils"
	kexec "k8s.io/utils/exec"
)

const (
	runningState = "running"
)

const (
	fstypeExt4 = "ext4"
	fstypeExt3 = "ext3"
	fstypeXfs  = "xfs"
)

// xfsMkfsConfig fixes the XFS on-disk format to what the cluster nodes' kernels
// can mount. The filesystem is made by xfsprogs in this image, but mounted by
// the node's kernel, and each xfsprogs release turns on newer incompatible
// features by default (6.14 sets nrext64, which needs kernel 5.19; 7.3 adds
// metadir, exchange and parent). The config file ships with xfsprogs.
// Raise it only when every supported node kernel is at least that version.
const xfsMkfsConfig = "/usr/share/xfsprogs/mkfs/lts_5.15.conf"

type prodAttachmentValidator struct{}

func (*prodAttachmentValidator) readFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}

func (*prodAttachmentValidator) evalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

// writeFile writes to an existing file, such as a sysfs attribute, without
// creating or truncating it.
func (*prodAttachmentValidator) writeFile(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}

	_, err = f.Write(data)

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}

// AttachmentValidator reads and writes the sysfs files of disk devices.
type AttachmentValidator interface {
	readFile(name string) ([]byte, error)
	evalSymlinks(path string) (string, error)
	writeFile(name string, data []byte) error
}

type findmntResponse struct {
	FileSystems []fileSystem `json:"filesystems"`
}

type fileSystem struct {
	Target      string `json:"target"`
	Propagation string `json:"propagation"`
	FsType      string `json:"fstype"`
	Options     string `json:"options"`
}

type volumeStatistics struct {
	availableBytes, totalBytes, usedBytes    int64
	availableInodes, totalInodes, usedInodes int64
}

const (
	// blkidExitStatusNoIdentifiers defines the exit code returned from blkid indicating that no devices have been found. See http://www.polarhome.com/service/man/?qf=blkid&tf=2&of=Alpinelinux for details.
	blkidExitStatusNoIdentifiers = 2
)

// Mounter is responsible for formatting and mounting volumes
type Mounter interface {
	// Format formats the source with the given filesystem type
	Format(source, fsType string) error

	// Mount mounts source to target with the given fstype and options.
	Mount(source, target, fsType string, options ...string) error

	// Unmount unmounts the given target
	Unmount(target string) error

	// IsAttached checks whether the source device is in the running state.
	IsAttached(source string) error

	// IsFormatted checks whether the source device is formatted or not. It
	// returns true if the source device is already formatted.
	IsFormatted(source string) (bool, error)

	// IsMounted checks whether the target path is a correct mount (i.e:
	// propagated). It returns true if it's mounted. An error is returned in
	// case of system errors or if it's mounted incorrectly.
	IsMounted(target string) (bool, error)

	GetDeviceName(mounter mount.Interface, mountPath string) (string, error)

	// GetStatistics returns capacity-related volume statistics for the given
	// volume path.
	GetStatistics(volumePath string) (volumeStatistics, error)

	// IsBlockDevice checks whether the device at the path is a block device
	IsBlockDevice(volumePath string) (bool, error)

	// RescanDevice makes the kernel read the SCSI disk's size again, so that
	// it sees a disk that Hyper-V has just expanded.
	RescanDevice(device string) error
}

// TODO(arslan): this is Linux only for now. Refactor this into a package with
// architecture specific code in the future, such as mounter_darwin.go,
// mounter_linux.go, etc..
type mounter struct {
	log                 *logrus.Entry
	kMounter            *mount.SafeFormatAndMount
	attachmentValidator AttachmentValidator
}

// newMounter returns a new mounter instance
func newMounter(log *logrus.Entry) *mounter {
	kMounter := &mount.SafeFormatAndMount{
		Interface: mount.New(""),
		Exec:      kexec.New(),
	}

	return &mounter{
		kMounter:            kMounter,
		log:                 log,
		attachmentValidator: &prodAttachmentValidator{},
	}
}

func (m *mounter) Format(source, fsType string) error {
	mkfsCmd := fmt.Sprintf("mkfs.%s", fsType)

	_, err := exec.LookPath(mkfsCmd)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%q executable not found in $PATH", mkfsCmd)
		}
		return err
	}

	mkfsArgs, err := formatArgs(source, fsType)
	if err != nil {
		return err
	}

	m.log.WithFields(logrus.Fields{
		"cmd":  mkfsCmd,
		"args": mkfsArgs,
	}).Info("executing format command")

	out, err := runCommand(mkfsCmd, mkfsArgs...)
	if err != nil {
		return fmt.Errorf("formatting disk failed: %w cmd: '%s %s' output: %q",
			err, mkfsCmd, strings.Join(mkfsArgs, " "), string(out))
	}

	return nil
}

// formatArgs returns the arguments for mkfs.<fsType> to format source.
func formatArgs(source, fsType string) ([]string, error) {
	if fsType == "" {
		return nil, errors.New("fs type is not specified for formatting the volume")
	}

	if source == "" {
		return nil, errors.New("source is not specified for formatting the volume")
	}

	switch fsType {
	case fstypeExt4, fstypeExt3:
		return []string{"-F", source}, nil
	case fstypeXfs:
		return []string{"-c", "options=" + xfsMkfsConfig, source}, nil
	default:
		return []string{source}, nil
	}
}

func (m *mounter) Mount(source, target, fsType string, opts ...string) error {
	mountCmd := "mount"
	mountArgs := []string{}

	if source == "" {
		return errors.New("source is not specified for mounting the volume")
	}

	if target == "" {
		return errors.New("target is not specified for mounting the volume")
	}

	// This is a raw block device mount. Create the mount point as a file
	// since bind mount device node requires it to be a file
	if fsType == "" {
		// create directory for target, os.Mkdirall is noop if directory exists
		err := os.MkdirAll(filepath.Dir(target), 0750)
		if err != nil {
			return fmt.Errorf("failed to create target directory for raw block bind mount: %w", err)
		}

		file, err := os.OpenFile(target, os.O_CREATE, 0660)
		if err != nil {
			return fmt.Errorf("failed to create target file for raw block bind mount: %w", err)
		}
		file.Close()
	} else {
		mountArgs = append(mountArgs, "-t", fsType)

		// create target, os.Mkdirall is noop if directory exists
		err := os.MkdirAll(target, 0750)
		if err != nil {
			return err
		}
	}

	// By default, xfs does not allow mounting of two volumes with the same filesystem uuid.
	// Force ignore this uuid to be able to mount volume + its clone / restored snapshot on the same node.
	if fsType == fstypeXfs {
		opts = append(opts, "nouuid")
	}

	// The kernel ignores ro when it makes a bind mount, and busybox mount,
	// unlike util-linux, doesn't remount the bind read-only afterwards. So
	// mount the bind writable, then remount it read-only.
	readOnlyBind := slices.Contains(opts, "bind") && slices.Contains(opts, "ro")

	if readOnlyBind {
		opts = slices.DeleteFunc(slices.Clone(opts), func(o string) bool { return o == "ro" })
	}

	if len(opts) > 0 {
		mountArgs = append(mountArgs, "-o", strings.Join(opts, ","))
	}

	mountArgs = append(mountArgs, source, target)

	m.log.WithFields(logrus.Fields{
		"cmd":  mountCmd,
		"args": mountArgs,
	}).Info("executing mount command")

	out, err := runCommand(mountCmd, mountArgs...)
	if err != nil {
		return fmt.Errorf("mounting failed: %w cmd: '%s %s' output: %q",
			err, mountCmd, strings.Join(mountArgs, " "), string(out))
	}

	if readOnlyBind {
		return m.remountReadOnly(target)
	}

	return nil
}

// remountReadOnly makes a bind mount read-only. If it can't, it unmounts the
// target, so that a read-only publish never leaves a writable mount.
func (m *mounter) remountReadOnly(target string) error {

	args := []string{"-o", "remount,bind,ro", target}

	m.log.WithFields(logrus.Fields{
		"cmd":  "mount",
		"args": args,
	}).Info("remounting the bind mount read-only")

	out, err := runCommand("mount", args...)

	if err == nil {
		return nil
	}

	err = fmt.Errorf("remounting read-only failed: %w output: %q", err, string(out))

	if uout, uerr := runCommand("umount", target); uerr != nil {
		return fmt.Errorf("%w; unmounting the writable bind failed too: %w output: %q", err, uerr, string(uout))
	}

	return err
}

func (m *mounter) Unmount(target string) error {
	return mount.CleanupMountPoint(target, m.kMounter, true)
}

// RescanDevice makes the kernel read the SCSI disk's size again. Linux sees a
// Hyper-V disk's new size only after the disk reports the change on its next
// I/O, so an idle disk keeps its old size until it is rescanned.
func (m *mounter) RescanDevice(device string) error {
	out, err := m.attachmentValidator.evalSymlinks(device)
	if err != nil {
		return fmt.Errorf("error evaluating the symbolic link %q: %w", device, err)
	}

	_, deviceName := filepath.Split(out)
	if deviceName == "" {
		return fmt.Errorf("error device name is empty for path %s", out)
	}

	rescanPath := fmt.Sprintf("/sys/class/block/%s/device/rescan", deviceName)
	if err := m.attachmentValidator.writeFile(rescanPath, []byte("1")); err != nil {
		return fmt.Errorf("error rescanning the device %q: %w", rescanPath, err)
	}

	return nil
}

func (m *mounter) IsAttached(source string) error {
	out, err := m.attachmentValidator.evalSymlinks(source)
	if err != nil {
		return fmt.Errorf("error evaluating the symbolic link %q: %w", source, err)
	}

	_, deviceName := filepath.Split(out)
	if deviceName == "" {
		return fmt.Errorf("error device name is empty for path %s", out)
	}

	deviceStateFilePath := fmt.Sprintf("/sys/class/block/%s/device/state", deviceName)
	deviceStateFileContent, err := m.attachmentValidator.readFile(deviceStateFilePath)
	if err != nil {
		return fmt.Errorf("error reading the device state file %q: %w", deviceStateFilePath, err)
	}

	// sysfs files end with a newline.
	state := strings.TrimSpace(string(deviceStateFileContent))
	if state != runningState {
		return fmt.Errorf("error comparing the state file content, expected: %s, got: %s", runningState, state)
	}

	return nil
}

func (m *mounter) IsFormatted(source string) (bool, error) {
	if source == "" {
		return false, errors.New("source is not specified")
	}

	blkidCmd := "blkid"
	_, err := exec.LookPath(blkidCmd)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return false, fmt.Errorf("%q executable not found in $PATH", blkidCmd)
		}
		return false, err
	}

	blkidArgs := []string{source}

	m.log.WithFields(logrus.Fields{
		"cmd":  blkidCmd,
		"args": blkidArgs,
	}).Info("checking if source is formatted")

	exitCode := 0
	//nolint:noctx // no context is ok, for now
	cmd := exec.Command(blkidCmd, blkidArgs...)
	err = cmd.Run()
	if err != nil {
		exitError, ok := err.(*exec.ExitError)
		if !ok {
			return false, fmt.Errorf("checking formatting failed: %w cmd: %q, args: %q", err, blkidCmd, blkidArgs)
		}
		ws := exitError.Sys().(syscall.WaitStatus)
		exitCode = ws.ExitStatus()
		if exitCode == blkidExitStatusNoIdentifiers {
			return false, nil
		}
		return false, fmt.Errorf("checking formatting failed: %w cmd: %q, args: %q", err, blkidCmd, blkidArgs)
	}

	return true, nil
}

func (m *mounter) IsMounted(target string) (bool, error) {
	if target == "" {
		return false, errors.New("target is not specified for checking the mount")
	}

	findmntCmd := "findmnt"
	_, err := exec.LookPath(findmntCmd)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return false, fmt.Errorf("%q executable not found in $PATH", findmntCmd)
		}
		return false, err
	}

	findmntArgs := []string{"-o", "TARGET,PROPAGATION,FSTYPE,OPTIONS", "-M", target, "-J"}

	m.log.WithFields(logrus.Fields{
		"cmd":  findmntCmd,
		"args": findmntArgs,
	}).Info("checking if target is mounted")

	out, err := runCommand(findmntCmd, findmntArgs...)
	if err != nil {
		// findmnt exits with non zero exit status if it couldn't find anything
		if strings.TrimSpace(string(out)) == "" {
			return false, nil
		}

		return false, fmt.Errorf("checking mounted failed: %w cmd: %q output: %q",
			err, findmntCmd, string(out))
	}

	// no response means there is no mount
	if len(out) == 0 {
		return false, nil
	}

	var resp *findmntResponse
	err = json.Unmarshal(out, &resp)
	if err != nil {
		return false, fmt.Errorf("couldn't unmarshal data: %q: %w", string(out), err)
	}

	targetFound := false
	for _, fs := range resp.FileSystems {
		// check if the mount is propagated correctly. It should be set to shared.
		if fs.Propagation != "shared" {
			return true, fmt.Errorf("mount propagation for target %q is not enabled", target)
		}

		// the mountpoint should match as well
		if fs.Target == target {
			targetFound = true
		}
	}

	return targetFound, nil
}

func (*mounter) GetDeviceName(mounter mount.Interface, mountPath string) (string, error) {
	devicePath, _, err := mount.GetDeviceNameFromMount(mounter, mountPath)
	return devicePath, err
}

func (m *mounter) GetStatistics(volumePath string) (volumeStatistics, error) {
	isBlock, err := m.IsBlockDevice(volumePath)
	if err != nil {
		return volumeStatistics{}, fmt.Errorf("failed to determine if volume %s is block device: %w", volumePath, err)
	}

	if isBlock {
		// See http://man7.org/linux/man-pages/man8/blockdev.8.html for details
		//nolint:govet // intentional redeclaration of err
		output, err := runCommand("blockdev", "getsize64", volumePath)
		if err != nil {
			return volumeStatistics{}, fmt.Errorf("error when getting size of block volume at path %s: output: %s, err: %w", volumePath, string(output), err)
		}
		strOut := strings.TrimSpace(string(output))
		gotSizeBytes, err := strconv.ParseInt(strOut, 10, 64)
		if err != nil {
			return volumeStatistics{}, fmt.Errorf("failed to parse size %s into int", strOut)
		}

		return volumeStatistics{
			totalBytes: gotSizeBytes,
		}, nil
	}

	var statfs unix.Statfs_t
	// See http://man7.org/linux/man-pages/man2/statfs.2.html for details.
	err = unix.Statfs(volumePath, &statfs)
	if err != nil {
		return volumeStatistics{}, err
	}

	volStats := volumeStatistics{
		availableBytes: int64(statfs.Bavail) * statfs.Bsize,                         //nolint:gosec // conversions are OK here
		totalBytes:     int64(statfs.Blocks) * statfs.Bsize,                         //nolint:gosec // conversions are OK here
		usedBytes:      (int64(statfs.Blocks) - int64(statfs.Bfree)) * statfs.Bsize, //nolint:gosec // conversions are OK here

		availableInodes: int64(statfs.Ffree),                       //nolint:gosec // conversions are OK here
		totalInodes:     int64(statfs.Files),                       //nolint:gosec // conversions are OK here
		usedInodes:      int64(statfs.Files) - int64(statfs.Ffree), //nolint:gosec // conversions are OK here
	}

	return volStats, nil
}

func (*mounter) IsBlockDevice(devicePath string) (bool, error) {
	var stat unix.Stat_t
	err := unix.Stat(devicePath, &stat)
	if err != nil {
		return false, err
	}

	return (stat.Mode & unix.S_IFMT) == unix.S_IFBLK, nil
}

// runCommand runs a command and returns its combined output. Tests replace it.
var runCommand = func(cmd string, args ...string) ([]byte, error) {
	return exec.Command(cmd, args...).CombinedOutput()
}
