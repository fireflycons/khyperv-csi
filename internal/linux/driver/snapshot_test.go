//go:build linux

package driver

import (
	"context"
	"time"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// addTestVolume adds a volume to the driver's fake client and returns its ID.
func addTestVolume(d *Driver) string {
	id := uuid.NewString()
	d.hypervClient.(*fakeClient).volumes[id] = &models.GetVHDResponse{
		Name:           "pvc-" + id,
		DiskIdentifier: id,
		Size:           constants.DefaultVolumeSizeInBytes,
	}
	return id
}

func (s *driverTestSuite) TestControllerGetCapabilitiesIncludesSnapshots() {

	d, _ := newControllerTestDriver()

	resp, err := d.ControllerGetCapabilities(context.Background(), &csi.ControllerGetCapabilitiesRequest{})
	s.Require().NoError(err)

	var rpcs []csi.ControllerServiceCapability_RPC_Type
	for _, c := range resp.Capabilities {
		rpcs = append(rpcs, c.GetRpc().GetType())
	}

	s.Require().Contains(rpcs, csi.ControllerServiceCapability_RPC_CREATE_DELETE_SNAPSHOT)
	s.Require().Contains(rpcs, csi.ControllerServiceCapability_RPC_LIST_SNAPSHOTS)
}

func (s *driverTestSuite) TestCreateSnapshotValidation() {

	d, volID := newControllerTestDriver()

	for _, tc := range []struct {
		name string
		req  *csi.CreateSnapshotRequest
		code codes.Code
	}{
		{"no name", &csi.CreateSnapshotRequest{SourceVolumeId: volID}, codes.InvalidArgument},
		{"no source", &csi.CreateSnapshotRequest{Name: "snap"}, codes.InvalidArgument},
		{"source not a UUID", &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: "pvc-1"}, codes.NotFound},
		{"missing source", &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: uuid.NewString()}, codes.NotFound},
	} {
		s.Run(tc.name, func() {
			_, err := d.CreateSnapshot(context.Background(), tc.req)
			s.Require().Equal(tc.code, status.Code(err), err)
		})
	}
}

func (s *driverTestSuite) TestCreateSnapshotIsIdempotent() {

	d, volID := newControllerTestDriver()
	req := &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: volID}

	first, err := d.CreateSnapshot(context.Background(), req)
	s.Require().NoError(err)

	snap := first.Snapshot
	s.Require().NoError(uuid.Validate(snap.SnapshotId))
	s.Require().Equal(volID, snap.SourceVolumeId)
	s.Require().Equal(constants.DefaultVolumeSizeInBytes, snap.SizeBytes)
	s.Require().True(snap.ReadyToUse)
	s.Require().WithinDuration(time.Now(), snap.CreationTime.AsTime(), time.Minute)

	again, err := d.CreateSnapshot(context.Background(), req)
	s.Require().NoError(err)
	s.Require().Equal(snap.SnapshotId, again.Snapshot.SnapshotId)
}

func (s *driverTestSuite) TestCreateSnapshotNameTakenByAnotherVolume() {

	d, volID := newControllerTestDriver()
	other := addTestVolume(d)

	_, err := d.CreateSnapshot(context.Background(), &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: volID})
	s.Require().NoError(err)

	_, err = d.CreateSnapshot(context.Background(), &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: other})
	s.Require().Equal(codes.AlreadyExists, status.Code(err), err)
}

func (s *driverTestSuite) TestCreateSnapshotReportsACopyInProgress() {

	d, volID := newControllerTestDriver()
	fake := d.hypervClient.(*fakeClient)
	fake.snapshots = map[string]*rest.GetSnapshotResponse{
		"id": {ID: uuid.NewString(), Name: "snap", SourceVolumeID: volID, ReadyToUse: false},
	}

	resp, err := d.CreateSnapshot(context.Background(), &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: volID})

	s.Require().NoError(err)
	s.Require().False(resp.Snapshot.ReadyToUse)
}

func (s *driverTestSuite) TestDeleteSnapshot() {

	d, volID := newControllerTestDriver()

	created, err := d.CreateSnapshot(context.Background(), &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: volID})
	s.Require().NoError(err)

	_, err = d.DeleteSnapshot(context.Background(), &csi.DeleteSnapshotRequest{SnapshotId: created.Snapshot.SnapshotId})
	s.Require().NoError(err)
	s.Require().Empty(d.hypervClient.(*fakeClient).snapshots)

	s.Run("again", func() {
		_, err := d.DeleteSnapshot(context.Background(), &csi.DeleteSnapshotRequest{SnapshotId: created.Snapshot.SnapshotId})
		s.Require().NoError(err)
	})

	s.Run("an ID that is not a UUID was never a snapshot", func() {
		_, err := d.DeleteSnapshot(context.Background(), &csi.DeleteSnapshotRequest{SnapshotId: "snap-1"})
		s.Require().NoError(err)
	})

	s.Run("no ID", func() {
		_, err := d.DeleteSnapshot(context.Background(), &csi.DeleteSnapshotRequest{})
		s.Require().Equal(codes.InvalidArgument, status.Code(err), err)
	})
}

func (s *driverTestSuite) TestListSnapshots() {

	d, volID := newControllerTestDriver()
	other := addTestVolume(d)

	var ids []string
	for _, req := range []*csi.CreateSnapshotRequest{
		{Name: "a", SourceVolumeId: volID},
		{Name: "b", SourceVolumeId: volID},
		{Name: "c", SourceVolumeId: other},
	} {
		resp, err := d.CreateSnapshot(context.Background(), req)
		s.Require().NoError(err)
		ids = append(ids, resp.Snapshot.SnapshotId)
	}

	list := func(req *csi.ListSnapshotsRequest) []string {
		resp, err := d.ListSnapshots(context.Background(), req)
		s.Require().NoError(err)

		var got []string
		for _, e := range resp.Entries {
			got = append(got, e.Snapshot.SnapshotId)
		}
		return got
	}

	s.Require().ElementsMatch(ids, list(&csi.ListSnapshotsRequest{}))
	s.Require().ElementsMatch(ids[:2], list(&csi.ListSnapshotsRequest{SourceVolumeId: volID}))
	s.Require().Equal([]string{ids[2]}, list(&csi.ListSnapshotsRequest{SnapshotId: ids[2]}))

	s.Run("IDs that are not UUIDs match nothing", func() {
		s.Require().Empty(list(&csi.ListSnapshotsRequest{SnapshotId: "snap-1"}))
		s.Require().Empty(list(&csi.ListSnapshotsRequest{SourceVolumeId: "pvc-1"}))
	})

	s.Run("pages", func() {
		resp, err := d.ListSnapshots(context.Background(), &csi.ListSnapshotsRequest{MaxEntries: 2})
		s.Require().NoError(err)
		s.Require().Len(resp.Entries, 2)
		s.Require().Equal("2", resp.NextToken)

		last, err := d.ListSnapshots(context.Background(), &csi.ListSnapshotsRequest{MaxEntries: 2, StartingToken: resp.NextToken})
		s.Require().NoError(err)
		s.Require().Len(last.Entries, 1)
		s.Require().Empty(last.NextToken)
	})

	s.Run("negative max entries", func() {
		_, err := d.ListSnapshots(context.Background(), &csi.ListSnapshotsRequest{MaxEntries: -1})
		s.Require().Equal(codes.InvalidArgument, status.Code(err), err)
	})

	s.Run("bad token", func() {
		_, err := d.ListSnapshots(context.Background(), &csi.ListSnapshotsRequest{StartingToken: "x"})
		s.Require().Equal(codes.Aborted, status.Code(err), err)
	})
}
