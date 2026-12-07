//go:build linux

package driver

import (
	"context"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// CreateSnapshot starts a snapshot of a volume. The service copies the volume
// in the background, and csi-snapshotter calls again with the same name until
// ReadyToUse is true. The function is idempotent.
func (d *Driver) CreateSnapshot(ctx context.Context, req *csi.CreateSnapshotRequest) (*csi.CreateSnapshotResponse, error) {

	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "CreateSnapshot name must be provided")
	}

	if req.SourceVolumeId == "" {
		return nil, status.Error(codes.InvalidArgument, "CreateSnapshot source volume ID must be provided")
	}

	log := d.log.WithFields(logrus.Fields{
		"snapshot_name":    req.Name,
		"source_volume_id": req.SourceVolumeId,
		"method":           "create_snapshot",
	})
	log.Info("create snapshot called")

	if !isValidId(req.SourceVolumeId) {
		// It would not be found
		return nil, status.Error(codes.NotFound, "CreateSnapshot invalid source volume ID")
	}

	resp, err := d.hypervClient.CreateSnapshot(ctx, req.Name, req.SourceVolumeId)

	if err != nil {
		return nil, processErrorReturn(err, log, "create snapshot")
	}

	log.WithFields(logrus.Fields{
		"snapshot_id":  resp.ID,
		"ready_to_use": resp.ReadyToUse,
	}).Info("snapshot created")

	return &csi.CreateSnapshotResponse{
		Snapshot: csiSnapshot(resp),
	}, nil
}

// DeleteSnapshot deletes a snapshot. The function is idempotent, so an
// invalid ID means it was already deleted.
func (d *Driver) DeleteSnapshot(ctx context.Context, req *csi.DeleteSnapshotRequest) (*csi.DeleteSnapshotResponse, error) {

	if req.SnapshotId == "" {
		return nil, status.Error(codes.InvalidArgument, "DeleteSnapshot snapshot ID must be provided")
	}

	log := d.log.WithFields(logrus.Fields{
		"snapshot_id": req.SnapshotId,
		"method":      "delete_snapshot",
	})
	log.Info("delete snapshot called")

	if !isValidId(req.SnapshotId) {
		log.Info("invalid snapshot ID, so there is nothing to delete")
		return &csi.DeleteSnapshotResponse{}, nil
	}

	if err := d.hypervClient.DeleteSnapshot(ctx, req.SnapshotId); err != nil {
		return nil, processErrorReturn(err, log, "delete snapshot")
	}

	log.Info("snapshot was deleted")
	return &csi.DeleteSnapshotResponse{}, nil
}

// ListSnapshots returns a page of snapshots, only those of the source volume
// or with the snapshot ID if either is given.
func (d *Driver) ListSnapshots(ctx context.Context, req *csi.ListSnapshotsRequest) (*csi.ListSnapshotsResponse, error) {

	log := d.log.WithFields(logrus.Fields{
		"max_entries":        req.MaxEntries,
		"req_starting_token": req.StartingToken,
		"source_volume_id":   req.SourceVolumeId,
		"snapshot_id":        req.SnapshotId,
		"method":             "list_snapshots",
	})
	log.Info("list snapshots called")

	if req.MaxEntries < 0 {
		return nil, status.Error(codes.InvalidArgument, "ListSnapshots max entries must not be negative")
	}

	// An ID that isn't a UUID matches no snapshot
	for _, id := range []string{req.SourceVolumeId, req.SnapshotId} {
		if id != "" && !isValidId(id) {
			return &csi.ListSnapshotsResponse{}, nil
		}
	}

	snapshots, err := d.hypervClient.ListSnapshots(ctx, int(req.MaxEntries), req.StartingToken, req.SourceVolumeId, req.SnapshotId)

	if err != nil {
		return nil, processErrorReturn(err, log, "list snapshots")
	}

	resp := &csi.ListSnapshotsResponse{
		NextToken: snapshots.NextToken,
		Entries:   make([]*csi.ListSnapshotsResponse_Entry, 0, len(snapshots.Snapshots)),
	}

	for _, snap := range snapshots.Snapshots {
		resp.Entries = append(resp.Entries, &csi.ListSnapshotsResponse_Entry{
			Snapshot: csiSnapshot(snap),
		})
	}

	log.WithField("num_snapshot_entries", len(resp.Entries)).Info("snapshots listed")
	return resp, nil
}

func csiSnapshot(snap *rest.GetSnapshotResponse) *csi.Snapshot {
	return &csi.Snapshot{
		SnapshotId:     snap.ID,
		SourceVolumeId: snap.SourceVolumeID,
		SizeBytes:      snap.Size,
		CreationTime:   timestamppb.New(snap.CreationTime),
		ReadyToUse:     snap.ReadyToUse,
	}
}
