//go:build windows

package controller

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coreos/go-semver/semver"
	"github.com/stretchr/testify/mock"

	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/models/rest/contract"
)

// TestContract sends each contract case's request to the service's routes and
// checks that the response is the case's fixture, which the client's tests
// decode (internal/hyperv/contract_test.go).
func (s *ControllerTestSuite) TestContract() {

	const storePath = `C:\Kubernetes Persistent Volumes\`

	disk := models.GetVHDResponse{
		Path:           storePath + contract.VolumeName + ";" + contract.VolumeID + ".vhdx",
		Name:           contract.VolumeName,
		Size:           contract.VolumeSize,
		DiskIdentifier: contract.VolumeID,
	}

	expanded := disk
	expanded.Size = contract.ExpandedSize

	host := contract.NodeID
	attachedDisk := disk
	attachedDisk.Host = &host

	vms := rest.ListVMResponse{
		VMs: []*rest.GetVMResponse{
			{Name: "node-1", ID: contract.NodeID, Path: `C:\ProgramData\Microsoft\Windows\Hyper-V`, Generation: 2},
			{Name: "node-2", ID: "3F2504E0-4F89-11D3-9A0C-0305E82C3301", Path: `C:\ProgramData\Microsoft\Windows\Hyper-V`, Generation: 1},
		},
	}

	snapshotTime, err := time.Parse(time.RFC3339Nano, contract.SnapshotTime)
	s.Require().NoError(err)

	snapshot := models.Snapshot{
		SnapshotID:     contract.SnapshotID,
		Name:           contract.SnapshotName,
		SourceVolumeID: contract.VolumeID,
		Size:           contract.VolumeSize,
		CreationTime:   snapshotTime,
	}

	// Sorted by ID and paged, the service sends the first two.
	snapshots := []models.Snapshot{
		{SnapshotID: "ffffffff-0000-4000-8000-000000000000", Name: "snap-3", SourceVolumeID: contract.VolumeID, Size: contract.VolumeSize, CreationTime: snapshotTime},
		snapshot,
		{SnapshotID: "c56a4180-65aa-42ec-a945-5fd21dec0538", Name: "snap-2", SourceVolumeID: contract.VolumeID, Size: contract.ExpandedSize, CreationTime: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)},
	}

	// DeleteSnapshot removes files itself, in a store of its own
	s.server.PVStore = s.T().TempDir()

	// The copies of the cases that create a volume from a source fail at
	// once, so that they make no PowerShell calls after the response.
	s.server.openFile = func(string) (io.ReadCloser, error) {
		return nil, errors.New("not copied in this test")
	}

	// The fixed disk isn't made in this test, so the job fails at once and
	// makes no PowerShell calls after the response.
	fixedOptions := make(chan rest.VolumeOptions, 1)
	s.server.newFixedDisk = func(_ context.Context, _ string, _ int64, options rest.VolumeOptions) error {
		fixedOptions <- options
		return errors.New("not made in this test")
	}

	// Each copy case starts with no copy tracked under the volume's name.
	newCopy := func() { s.server.volumeJobs = map[string]string{} }

	// What each PowerShell call made by the handler returns, in order.
	ok := func(v any) func() {
		return func() { s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(v), "", nil).Once() }
	}
	empty := func() { s.shell.EXPECT().Execute(mock.Anything).Return("", "", nil).Once() }
	notFound := func() {
		s.shell.EXPECT().Execute(mock.Anything).
			Return("", "NOT_FOUND : Disk "+contract.MissingVolumeName+" not found", errors.New("exit status 1")).Once()
	}

	shellCalls := map[string][]func(){
		// The disk does not exist yet, then New-PVDisk creates it.
		contract.CreateVolume: {notFound, ok(disk)},
		// As above, with the options passed to New-PVDisk.
		contract.CreateVolumeOpts: {notFound, func() {
			s.shell.EXPECT().Execute(mock.MatchedBy(func(cmd string) bool {
				return strings.Contains(cmd, "-BlockSizeBytes 1048576") &&
					strings.Contains(cmd, "-LogicalSectorSizeBytes 4096") &&
					strings.Contains(cmd, "-PhysicalSectorSizeBytes 4096")
			})).Return(s.JSON(disk), "", nil).Once()
		}},
		contract.GetVolume: {ok(disk)},
		// Not found by ID, then not found by name.
		contract.GetVolumeMissing: {notFound, notFound},
		contract.DeleteVolume:     {empty},
		// Get-PVDisk, then Resize-PVDisk.
		contract.ExpandVolume: {ok(disk), ok(expanded)},
		contract.ListVolumes: {ok(models.ListVHDResponse{
			VHDs: []models.GetVHDResponse{
				attachedDisk,
				{
					Path:           storePath + "pvc-2;3F2504E0-4F89-11D3-9A0C-0305E82C3301.vhdx",
					Name:           "pvc-2",
					Size:           contract.ExpandedSize,
					DiskIdentifier: "3F2504E0-4F89-11D3-9A0C-0305E82C3301",
				},
			},
			NextToken: "2",
		})},
		contract.GetCapacity: {ok(models.GetCapacityResponse{FreeSpaceBytes: contract.FreeSpace})},
		// Get-PVDisk, then Mount-PVDisk.
		contract.PublishVolume: {ok(disk), ok(models.AttachedDrive{ID: contract.VolumeID, VMID: contract.NodeID, Path: disk.Path})},
		// Get-PVDisk, then Dismount-PVDisk.
		contract.UnpublishVolume: {ok(disk), empty},
		contract.ListVMs:         {ok(vms)},
		contract.GetVM:           {ok(vms)},
		contract.HealthCheck: {func() {
			s.shell.EXPECT().Version().Return(semver.New("5.1.0")).Once()
		}},
		// Get-PVSnapshots finds it finished.
		contract.CreateSnapshot: {ok([]models.Snapshot{snapshot})},
		// No PowerShell: the service deletes the files.
		contract.DeleteSnapshot: {},
		contract.ListSnapshots:  {ok(snapshots)},
		// The volume isn't found by name, Get-PVSnapshots finds the snapshot,
		// whose file is in the store, and Confirm-PVCapacity finds room.
		contract.RestoreSnapshot: {newCopy, func() {
			dir := s.server.snapshotStore()
			s.Require().NoError(os.MkdirAll(dir, dirMode))
			s.Require().NoError(os.WriteFile(filepath.Join(dir, copyFileName(contract.SnapshotName, contract.SnapshotID)), nil, 0o600))
		}, notFound, ok([]models.Snapshot{snapshot}), empty},
		// The volume isn't found by name, the source is found by ID,
		// Confirm-PVCapacity finds room, then the copy is made from a shadow.
		contract.CloneVolume: {newCopy, notFound, ok(disk), empty, func() {
			s.expectShadow("New-PVShadow", s.JSON(models.Shadow{ID: "{3F2504E0-4F89-11D3-9A0C-0305E82C3301}", Path: disk.Path}))
			s.expectShadow("Remove-PVShadow", "")
		}},
		// The volume isn't found by name, and Confirm-PVCapacity finds room.
		contract.CreateFixed: {newCopy, notFound, empty},
	}

	s.Require().Len(shellCalls, len(contract.Cases), "every contract case needs its shell calls here")

	router := s.newRouteTestRouter()

	for _, c := range contract.Cases {
		s.Run(c.Name, func() {
			calls, found := shellCalls[c.Name]
			s.Require().True(found, "no shell calls for case %q", c.Name)

			for _, call := range calls {
				call()
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(s.T().Context(), c.Method, c.Target, http.NoBody))

			s.Require().Equal(c.Status, rec.Code, rec.Body.String())

			if body := c.Body(); body != nil {
				s.Require().JSONEq(string(body), rec.Body.String())
			} else {
				s.Require().Empty(rec.Body.String())
			}
		})
	}

	select {
	case options := <-fixedOptions:
		s.Require().Equal(rest.VolumeOptions{Fixed: true, LogicalSectorSize: 4096}, options)
	case <-time.After(5 * time.Second):
		s.Fail("the fixed disk was not made")
	}
}
