//go:build windows

package controller

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
)

const (
	copyName     = "pvc-2"
	copySnapshot = "a3bb189e-8bf9-4888-9912-ace4e6543002"
)

// restoreSetup gives the server its own PV store holding a finished snapshot
// file of the source disk, and returns the snapshot and its file's content.
func (s *ControllerTestSuite) restoreSetup() (snapshot *models.Snapshot, content []byte) {

	disk := s.snapshotSetup()
	content = bytes.Repeat([]byte("snap"), 1000)
	path := filepath.Join(s.server.snapshotStore(), copyFileName(snapName, copySnapshot))

	s.Require().NoError(os.MkdirAll(s.server.snapshotStore(), dirMode))
	s.Require().NoError(os.WriteFile(path, content, 0o600))

	return &models.Snapshot{
		SnapshotID:     copySnapshot,
		Name:           snapName,
		SourceVolumeID: disk.DiskIdentifier,
		Size:           disk.Size,
	}, content
}

// expectDiskNotFound expects Get-PVDisk to find no disk.
func (s *ControllerTestSuite) expectDiskNotFound() {
	const stderr = "NOT_FOUND : not found"
	s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "Get-PVDisk")
	})).Return("", stderr, errors.New(stderr)).Once()
}

// expectRestore expects the calls that start restoring the snapshot: the
// volume isn't found by name, the snapshot is, and there is room.
func (s *ControllerTestSuite) expectRestore(snapshot *models.Snapshot) {
	s.expectDiskNotFound()
	s.expectMain("Get-PVSnapshots", s.JSON([]*models.Snapshot{snapshot}))
	s.expectMain("Confirm-PVCapacity", "")
}

// expectInitialize expects the call that ends a copy, and returns the copy's
// new disk.
func (s *ControllerTestSuite) expectInitialize(size int64) *models.GetVHDResponse {

	id := strings.ToUpper(uuid.NewString())
	disk := &models.GetVHDResponse{
		Path:           filepath.Join(s.server.PVStore, copyFileName(copyName, id)),
		Name:           copyName,
		Size:           size,
		DiskIdentifier: id,
	}

	s.expectMain("Initialize-PVDiskCopy", s.JSON(disk))

	return disk
}

// allowInitialize allows the call that ends a held copy, which is made if
// the copy is released before the server closes.
func (s *ControllerTestSuite) allowInitialize() {
	s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "Initialize-PVDiskCopy")
	})).Return("", "INTERNAL : test ended", errors.New("test ended")).Maybe()
}

func (s *ControllerTestSuite) TestCreateVolumeFromSnapshot() {

	snapshot, content := s.restoreSetup()
	s.expectRestore(snapshot)
	newDisk := s.expectInitialize(snapshot.Size)

	_, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.Aborted, err)
	jobID := s.server.volumeJobs[copyName]
	s.waitForCopy(jobID, filecopy.Done)

	got, err := os.ReadFile(newDisk.Path)
	s.Require().NoError(err)
	s.Require().Equal(content, got)

	// Called again once done: the volume is found by name
	s.expectMain("Get-PVDisk", s.JSON(newDisk))

	resp, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.Require().NoError(err)
	s.Require().Equal(newDisk.DiskIdentifier, resp.ID)
	s.Require().Empty(s.server.volumeJobs)
	_, known := s.server.copies.Status(jobID)
	s.Require().False(known)
}

func (s *ControllerTestSuite) TestCreateVolumeFromVolumeUsesShadow() {

	disk := s.snapshotSetup()
	size := 2 * disk.Size

	s.expectDiskNotFound()
	s.expectMain("Get-PVDisk", s.JSON(disk))
	s.expectMain("Confirm-PVCapacity", "")
	s.expectShadow("New-PVShadow", s.JSON(models.Shadow{ID: snapShadowID, Path: disk.Path}))
	s.expectShadow("Remove-PVShadow", "")
	newDisk := s.expectInitialize(size)

	_, err := s.server.CreateVolume(copyName, size, rest.VolumeOptions{}, rest.VolumeSource{VolumeID: snapSourceID})

	s.requireCode(codes.Aborted, err)
	s.waitForCopy(s.server.volumeJobs[copyName], filecopy.Done)

	want, _ := os.ReadFile(disk.Path)
	got, err := os.ReadFile(newDisk.Path)
	s.Require().NoError(err)
	s.Require().Equal(want, got)
}

func (s *ControllerTestSuite) TestCreateVolumeWhileCopyingMakesNoCalls() {

	snapshot, _ := s.restoreSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectRestore(snapshot)
	s.allowInitialize()

	_, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})
	s.requireCode(codes.Aborted, err)
	<-held.started

	// No more shell calls are expected
	_, err = s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.Aborted, err)
}

func (s *ControllerTestSuite) TestCreateVolumeFromMissingSnapshot() {

	s.restoreSetup()
	s.expectDiskNotFound()
	s.expectMain("Get-PVSnapshots", "[]")

	_, err := s.server.CreateVolume(copyName, 1<<30, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: uuid.NewString()})

	s.requireCode(codes.NotFound, err)
	s.Require().Empty(s.server.volumeJobs)
}

func (s *ControllerTestSuite) TestCreateVolumeFromSnapshotWithoutFile() {

	snapshot, _ := s.restoreSetup()
	s.Require().NoError(os.Remove(filepath.Join(s.server.snapshotStore(), copyFileName(snapName, copySnapshot))))
	s.expectDiskNotFound()
	s.expectMain("Get-PVSnapshots", s.JSON([]*models.Snapshot{snapshot}))

	_, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.NotFound, err)
}

func (s *ControllerTestSuite) TestCreateVolumeSmallerThanSource() {

	snapshot, _ := s.restoreSetup()
	s.expectDiskNotFound()
	s.expectMain("Get-PVSnapshots", s.JSON([]*models.Snapshot{snapshot}))

	_, err := s.server.CreateVolume(copyName, snapshot.Size/2, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.OutOfRange, err)
}

func (s *ControllerTestSuite) TestCreateVolumeFailedCopyIsReportedOnce() {

	snapshot, _ := s.restoreSetup()
	s.server.openFile = func(string) (io.ReadCloser, error) {
		return nil, errors.New("snapshot file vanished")
	}
	s.expectRestore(snapshot)

	_, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})
	s.requireCode(codes.Aborted, err)

	jobID := s.server.volumeJobs[copyName]
	s.waitForCopy(jobID, filecopy.Failed)

	_, err = s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.Internal, err)
	s.Require().ErrorContains(err, "snapshot file vanished")
	s.Require().Empty(s.server.volumeJobs, "the failed job is forgotten, so a retry starts again")
}

func (s *ControllerTestSuite) TestCreateVolumeRemovesLeftoverCopies() {

	snapshot, _ := s.restoreSetup()
	held := s.holdCopies()
	defer held.Release()

	leftover := filepath.Join(s.server.copyingVolumes(), copyFileName(copyName, uuid.NewString()))
	other := filepath.Join(s.server.copyingVolumes(), copyFileName("pvc-3", uuid.NewString()))
	s.Require().NoError(os.MkdirAll(s.server.copyingVolumes(), dirMode))
	s.Require().NoError(os.WriteFile(leftover, []byte("partial"), 0o600))
	s.Require().NoError(os.WriteFile(other, []byte("partial"), 0o600))
	s.expectRestore(snapshot)
	s.allowInitialize()

	_, err := s.server.CreateVolume(copyName, snapshot.Size, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: copySnapshot})

	s.requireCode(codes.Aborted, err)
	s.Require().NoFileExists(leftover)
	s.Require().FileExists(other)
}

func (s *ControllerTestSuite) TestRemoveLeftoverCopies() {

	s.server.PVStore = s.T().TempDir()

	partials := []string{
		filepath.Join(s.server.copyingSnapshots(), copyFileName(snapName, uuid.NewString())),
		filepath.Join(s.server.copyingVolumes(), copyFileName(copyName, uuid.NewString())),
	}

	for _, p := range partials {
		s.Require().NoError(os.MkdirAll(filepath.Dir(p), dirMode))
		s.Require().NoError(os.WriteFile(p, []byte("partial"), 0o600))
	}

	// Not copies: left alone
	volume := filepath.Join(s.server.PVStore, copyFileName("pvc-1", snapSourceID))
	snapshot := filepath.Join(s.server.snapshotStore(), copyFileName(snapName, copySnapshot))
	marker := filepath.Join(s.server.shadowMarkers(), snapShadowID)

	for _, p := range []string{volume, snapshot, marker} {
		s.Require().NoError(os.MkdirAll(filepath.Dir(p), dirMode))
		s.Require().NoError(os.WriteFile(p, nil, 0o600))
	}

	s.server.removeLeftoverCopies()

	for _, p := range partials {
		s.Require().NoFileExists(p)
	}

	s.Require().FileExists(volume)
	s.Require().FileExists(snapshot)
	s.Require().FileExists(marker, "shadow markers are for Remove-PVOrphanShadows")
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_LEFTOVER_COPIES))
}

func (s *ControllerTestSuite) TestRemoveLeftoverCopiesWithNoCopyingFolder() {

	s.server.PVStore = s.T().TempDir()

	s.server.removeLeftoverCopies()

	s.Require().False(s.logBuffer.ContainsMessage(messages.CONTROLLER_LEFTOVER_COPIES))
}
