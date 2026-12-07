//go:build windows

package controller

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

const (
	snapName     = "snap-1"
	snapSourceID = "0F8FAD5B-D9CB-469F-A165-70867728950E"
	snapShadowID = "{3F2504E0-4F89-11D3-9A0C-0305E82C3301}"
	waitFor      = 5 * time.Second
)

// snapshotSetup gives the server its own PV store holding a source disk file,
// and returns the disk.
func (s *ControllerTestSuite) snapshotSetup() *models.GetVHDResponse {

	s.server.PVStore = s.T().TempDir()

	disk := &models.GetVHDResponse{
		Path:           filepath.Join(s.server.PVStore, "pvc-1;"+snapSourceID+".vhdx"),
		Name:           "pvc-1",
		Size:           1 << 30,
		FileSize:       4 << 20,
		DiskIdentifier: snapSourceID,
	}

	s.Require().NoError(os.WriteFile(disk.Path, bytes.Repeat([]byte("vhdx"), 1000), 0o600))

	return disk
}

// expectNewCopy expects the calls that start a snapshot of disk: no finished
// snapshot, the source disk, the capacity check, then the shadow, which is
// removed when the copy ends. The shadow "path" is the disk file itself.
func (s *ControllerTestSuite) expectNewCopy(disk *models.GetVHDResponse) {
	s.expectMain("Get-PVSnapshots", "[]")
	s.expectMain("Get-PVDisk", s.JSON(disk))
	s.expectMain("Confirm-PVCapacity", "")
	s.expectShadow("New-PVShadow", s.JSON(models.Shadow{ID: snapShadowID, Path: disk.Path}))
	s.expectShadow("Remove-PVShadow", "")
}

func (s *ControllerTestSuite) expectMain(cmdlet, stdout string) {
	s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, cmdlet)
	})).Return(stdout, "", nil).Once()
}

func (s *ControllerTestSuite) expectShadow(cmdlet, stdout string) {
	s.shadowShell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, cmdlet)
	})).Return(stdout, "", nil).Once()
}

func (s *ControllerTestSuite) waitForCopy(id string, want filecopy.State) {
	s.Require().Eventually(func() bool {
		status, ok := s.server.copies.Status(id)
		return ok && status.State == want
	}, waitFor, 10*time.Millisecond)
}

// heldOpen makes copies read from a source that blocks until released.
type heldOpen struct {
	started  chan struct{}
	release  chan struct{}
	once     atomic.Bool
	released atomic.Bool
}

func (s *ControllerTestSuite) holdCopies() *heldOpen {

	h := &heldOpen{started: make(chan struct{}), release: make(chan struct{})}

	s.server.openFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(h), nil
	}

	return h
}

func (h *heldOpen) Read(p []byte) (int, error) {
	if h.once.CompareAndSwap(false, true) {
		close(h.started)
	}
	<-h.release
	return 0, io.EOF
}

func (h *heldOpen) Release() {
	if h.released.CompareAndSwap(false, true) {
		close(h.release)
	}
}

func (s *ControllerTestSuite) TestCreateSnapshotCopiesThenIsReady() {

	disk := s.snapshotSetup()
	s.expectNewCopy(disk)

	resp, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.Require().NoError(err)
	s.Require().False(resp.ReadyToUse)
	s.Require().NoError(uuid.Validate(resp.ID))
	s.Require().Equal(snapSourceID, resp.SourceVolumeID)
	s.Require().Equal(disk.Size, resp.Size)

	s.waitForCopy(resp.ID, filecopy.Done)

	final := filepath.Join(s.server.PVStore, snapshotDir, snapName+";"+resp.ID+".vhdx")
	want, _ := os.ReadFile(disk.Path)
	got, err := os.ReadFile(final)
	s.Require().NoError(err)
	s.Require().Equal(want, got)
	s.Require().NoFileExists(filepath.Join(s.server.copyingSnapshots(), snapName+";"+resp.ID+".vhdx"))

	// Called again once done: the finished file is the record
	s.expectMain("Get-PVSnapshots", s.JSON([]models.Snapshot{{
		SnapshotID:     resp.ID,
		Name:           snapName,
		SourceVolumeID: snapSourceID,
		Size:           disk.Size,
		CreationTime:   resp.CreationTime,
	}}))

	again, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.Require().NoError(err)
	s.Require().True(again.ReadyToUse)
	s.Require().Equal(resp.ID, again.ID)
}

func (s *ControllerTestSuite) TestCreateSnapshotWhileCopyingMakesNoCalls() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectNewCopy(disk)

	first, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)
	<-held.started

	// No more shell calls are expected
	again, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.Require().NoError(err)
	s.Require().False(again.ReadyToUse)
	s.Require().Equal(first.ID, again.ID)
}

func (s *ControllerTestSuite) TestCreateSnapshotWhileCopyingFromAnotherVolume() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectNewCopy(disk)

	_, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)

	_, err = s.server.CreateSnapshot(snapName, uuid.NewString())

	s.requireCode(codes.AlreadyExists, err)
}

// TestCopyDoesNotBlockOtherCalls is the requirement for copies: while one
// runs, the other routes are served as usual.
func (s *ControllerTestSuite) TestCopyDoesNotBlockOtherCalls() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectNewCopy(disk)

	_, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)
	<-held.started

	s.expectMain("Get-PVDisks", s.JSON(models.ListVHDResponse{VHDs: []models.GetVHDResponse{*disk}}))

	router := s.newRouteTestRouter()
	rec := httptest.NewRecorder()
	start := time.Now()

	router.ServeHTTP(rec, httptest.NewRequestWithContext(s.T().Context(), http.MethodGet, "/volumes", http.NoBody))

	s.Require().Equal(http.StatusOK, rec.Code, rec.Body.String())
	s.Require().Less(time.Since(start), time.Second)
}

func (s *ControllerTestSuite) TestCreateSnapshotFailedCopyIsReportedOnce() {

	disk := s.snapshotSetup()
	s.server.openFile = func(string) (io.ReadCloser, error) {
		return nil, errors.New("shadow path vanished")
	}
	s.expectNewCopy(disk)

	resp, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)

	s.waitForCopy(resp.ID, filecopy.Failed)

	_, err = s.server.CreateSnapshot(snapName, snapSourceID)
	s.requireCode(codes.Internal, err)
	s.Require().ErrorContains(err, "shadow path vanished")

	_, known := s.server.copies.Status(resp.ID)
	s.Require().False(known, "the failed job is forgotten, so a retry starts again")
}

func (s *ControllerTestSuite) TestCreateSnapshotExistsWithAnotherSource() {

	s.snapshotSetup()
	s.expectMain("Get-PVSnapshots", s.JSON([]models.Snapshot{{
		SnapshotID:     uuid.NewString(),
		Name:           snapName,
		SourceVolumeID: uuid.NewString(),
	}}))

	_, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.requireCode(codes.AlreadyExists, err)
}

func (s *ControllerTestSuite) TestCreateSnapshotOfMissingVolume() {

	s.snapshotSetup()
	s.expectMain("Get-PVSnapshots", "[]")
	s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "Get-PVDisk")
	})).Return("", "NOT_FOUND : Volume with id '"+snapSourceID+"' not found.", errors.New("exit status 1")).Once()

	_, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.requireCode(codes.NotFound, err)
}

func (s *ControllerTestSuite) TestCreateSnapshotWithoutSpace() {

	disk := s.snapshotSetup()
	s.expectMain("Get-PVSnapshots", "[]")
	s.expectMain("Get-PVDisk", s.JSON(disk))
	s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "Confirm-PVCapacity") && strings.Contains(cmd, "-Bytes 4194304")
	})).Return("", "RESOURCE_EXHAUSTED : Insufficient storage", errors.New("exit status 1")).Once()

	_, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.requireCode(codes.ResourceExhausted, err)
}

// TestCreateSnapshotKeepsItsIDAfterAFailedCopy: csi-snapshotter keeps the ID
// from the first call, so the copy started again must have the same ID. So
// must one started after a restart, which forgets the jobs.
func (s *ControllerTestSuite) TestCreateSnapshotKeepsItsIDAfterAFailedCopy() {

	disk := s.snapshotSetup()
	s.server.openFile = func(string) (io.ReadCloser, error) {
		return nil, errors.New("read failed")
	}
	s.expectNewCopy(disk)

	first, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)
	s.waitForCopy(first.ID, filecopy.Failed)

	_, err = s.server.CreateSnapshot(snapName, snapSourceID)
	s.requireCode(codes.Internal, err)

	s.server.openFile = openFile
	s.expectNewCopy(disk)

	again, err := s.server.CreateSnapshot(snapName, snapSourceID)

	s.Require().NoError(err)
	s.Require().Equal(first.ID, again.ID)
	s.waitForCopy(again.ID, filecopy.Done)
}

func (s *ControllerTestSuite) TestSnapshotIDDependsOnlyOnTheName() {
	id := snapshotID("snap-1")

	s.Require().Equal(id, snapshotID("snap-1"))
	s.Require().NotEqual(id, snapshotID("snap-2"))
	s.Require().NoError(uuid.Validate(id))
}

func (s *ControllerTestSuite) TestDeleteSnapshotStopsItsCopy() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	s.expectNewCopy(disk)

	resp, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)
	<-held.started

	// The canceled copy ends at its next read
	go func() {
		time.Sleep(50 * time.Millisecond)
		held.Release()
	}()

	s.Require().NoError(s.server.DeleteSnapshot(resp.ID))

	_, known := s.server.copies.Status(resp.ID)
	s.Require().False(known)
	s.Require().Empty(s.server.snapshotJobs)
	s.Require().Empty(findCopyFiles(s.server.copyingSnapshots(), "", resp.ID))
}

func (s *ControllerTestSuite) TestDeleteSnapshotRemovesItsFiles() {

	s.snapshotSetup()
	id := uuid.NewString()
	other := filepath.Join(s.server.snapshotStore(), "snap-2;"+uuid.NewString()+".vhdx")

	for _, path := range []string{
		filepath.Join(s.server.snapshotStore(), snapName+";"+id+".vhdx"),
		filepath.Join(s.server.copyingSnapshots(), snapName+";"+strings.ToUpper(id)+".vhdx"),
		other,
	} {
		s.Require().NoError(os.MkdirAll(filepath.Dir(path), dirMode))
		s.Require().NoError(os.WriteFile(path, []byte("x"), 0o600))
	}

	s.Require().NoError(s.server.DeleteSnapshot(id))

	s.Require().Empty(findCopyFiles(s.server.snapshotStore(), "", id))
	s.Require().Empty(findCopyFiles(s.server.copyingSnapshots(), "", id))
	s.Require().FileExists(other)
}

func (s *ControllerTestSuite) TestDeleteMissingSnapshot() {

	s.snapshotSetup()

	s.Require().NoError(s.server.DeleteSnapshot(uuid.NewString()))
}

func (s *ControllerTestSuite) TestListSnapshotsIncludesCopiesInProgress() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectNewCopy(disk)

	copying, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)

	otherSource := uuid.NewString()
	finished := []models.Snapshot{
		{SnapshotID: "00000000-0000-0000-0000-000000000001", Name: "a", SourceVolumeID: snapSourceID},
		{SnapshotID: "ffffffff-0000-0000-0000-000000000001", Name: "b", SourceVolumeID: otherSource},
	}

	s.expectMain("Get-PVSnapshots", s.JSON(finished))
	all, err := s.server.ListSnapshots(0, "", "", "")
	s.Require().NoError(err)

	s.Require().Len(all.Snapshots, 3)
	s.Require().Equal(finished[0].SnapshotID, all.Snapshots[0].ID, "sorted by ID")
	s.Require().Equal(finished[1].SnapshotID, all.Snapshots[2].ID)

	for _, snap := range all.Snapshots {
		s.Require().Equal(snap.ID != copying.ID, snap.ReadyToUse)
	}

	s.expectMain("Get-PVSnapshots", s.JSON(finished))
	bySource, err := s.server.ListSnapshots(0, "", otherSource, "")
	s.Require().NoError(err)
	s.Require().Len(bySource.Snapshots, 1)
	s.Require().Equal(finished[1].SnapshotID, bySource.Snapshots[0].ID)

	s.expectMain("Get-PVSnapshots", s.JSON(finished))
	page, err := s.server.ListSnapshots(2, "", "", "")
	s.Require().NoError(err)
	s.Require().Len(page.Snapshots, 2)
	s.Require().Equal("2", page.NextToken)
}

func (s *ControllerTestSuite) TestListSnapshotsByIDOfCopyInProgress() {

	disk := s.snapshotSetup()
	held := s.holdCopies()
	defer held.Release()
	s.expectNewCopy(disk)

	copying, err := s.server.CreateSnapshot(snapName, snapSourceID)
	s.Require().NoError(err)

	s.expectMain("Get-PVSnapshots", "[]")
	resp, err := s.server.ListSnapshots(0, "", "", strings.ToUpper(copying.ID))

	s.Require().NoError(err)
	s.Require().Len(resp.Snapshots, 1)
	s.Require().False(resp.Snapshots[0].ReadyToUse)
}

func (s *ControllerTestSuite) TestSelectPage() {

	items := []int{1, 2, 3, 4, 5}

	for _, tc := range []struct {
		name       string
		maxEntries int32
		token      string
		want       []int
		next       string
		code       codes.Code
	}{
		{name: "all", want: items},
		{name: "first page", maxEntries: 2, want: []int{1, 2}, next: "2"},
		{name: "middle page", maxEntries: 2, token: "2", want: []int{3, 4}, next: "4"},
		{name: "last page", maxEntries: 2, token: "4", want: []int{5}},
		{name: "token at the end", token: "5", want: []int{}},
		{name: "token past the end", token: "6", code: codes.Aborted},
		{name: "bad token", token: "x", code: codes.Aborted},
		{name: "negative token", token: "-1", code: codes.Aborted},
	} {
		s.Run(tc.name, func() {
			page, next, err := selectPage(items, tc.maxEntries, tc.token)

			if tc.code != codes.OK {
				s.requireCode(tc.code, err)
				return
			}

			s.Require().NoError(err)
			s.Require().Equal(tc.want, page)
			s.Require().Equal(tc.next, next)
		})
	}
}

func (s *ControllerTestSuite) requireCode(code codes.Code, err error) {
	s.Require().Error(err)

	restErr := &rest.Error{}
	s.Require().ErrorAs(err, &restErr)
	s.Require().Equal(code, restErr.Code, restErr.Message)
}
