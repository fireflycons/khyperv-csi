//go:build windows

// NOTES:
//
// A volume restored from a snapshot, or cloned from another volume, is a copy
// of its source's VHDX. CSI has no "pending" state for a volume, so while the
// copy runs, CreateVolume returns ABORTED, and external-provisioner calls
// again with the same name until it gets the volume.
//
// The copy is written to .copying\volumes\<name>;<job id>.vhdx. When it is
// complete, Initialize-PVDiskCopy gives it a new DiskIdentifier, because a
// volume's ID is its DiskIdentifier, and only then is it renamed to
// <name>;<new id>.vhdx in the PV store. So a volume never appears under its
// final name with its source's ID.

package controller

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

const volumeDir = "volumes"

func (s *controllerServer) copyingVolumes() string {
	return filepath.Join(s.PVStore, copyingDir, volumeDir)
}

// copyInProgress is the answer while a volume is copied, or made fixed, in
// the background.
func copyInProgress(name string) error {
	return rest.NewError(codes.Aborted, fmt.Sprintf("volume %s is being written in the background", name))
}

// volumeCopyStatus returns ABORTED while the volume's copy, or the making of
// a fixed volume, runs, and the job's error, once, if it failed. It returns nil if there is no copy, or it
// is done. The caller holds copyMu.
func (s *controllerServer) volumeCopyStatus(name string, log *logrus.Entry) error {

	jobID, ok := s.volumeJobs[name]

	if !ok {
		return nil
	}

	status, known := s.copies.Status(jobID)

	if known && status.State == filecopy.Running {
		log.WithField("copied_bytes", status.Copied).Debug(messages.CONTROLLER_VOLUME_COPYING)
		return copyInProgress(name)
	}

	delete(s.volumeJobs, name)
	s.copies.Forget(jobID)

	if known && status.State == filecopy.Failed {
		// Forgotten, so the next call starts again
		return s.processError(
			rest.NewError(codes.Internal, "writing the volume failed: "+status.Err.Error()),
			log,
			messages.CONTROLLER_CREATE_VOLUME_FAILED,
		)
	}

	return nil
}

// startVolumeCopy starts copying the source into a new volume, and returns
// ABORTED for the provisioner to call again, or the error that stopped it.
// The caller holds copyMu.
func (s *controllerServer) startVolumeCopy(name string, size int64, source rest.VolumeSource, log *logrus.Entry) error {

	var (
		sourcePath    string
		sourceSize    int64
		throughShadow bool
	)

	switch {
	case source.SnapshotID != "":
		snapshots, err := vhd.ListSnapshots(s.runner, s.snapshotStore(), source.SnapshotID, "")

		if err != nil {
			return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
		}

		files := findCopyFiles(s.snapshotStore(), "", source.SnapshotID)

		if len(snapshots) == 0 || len(files) == 0 {
			// A snapshot still being copied isn't in the store yet
			return s.processError(
				rest.NewError(codes.NotFound, fmt.Sprintf("snapshot %s not found, or not ready", source.SnapshotID)),
				log,
				messages.CONTROLLER_CREATE_VOLUME_FAILED,
			)
		}

		// Finished snapshots are never written, so need no shadow
		sourcePath, sourceSize = files[0].path, snapshots[0].Size

	default:
		vol, err := vhd.GetByID(s.runner, s.PVStore, source.VolumeID)

		if err != nil {
			return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
		}

		// The source may be attached and in use
		sourcePath, sourceSize, throughShadow = vol.Path, vol.Size, true
	}

	if size < sourceSize {
		return s.processError(
			rest.NewError(codes.OutOfRange, fmt.Sprintf("requested size %d is smaller than the source's %d", size, sourceSize)),
			log,
			messages.CONTROLLER_CREATE_VOLUME_FAILED,
		)
	}

	if err := vhd.ConfirmCapacity(s.runner, s.PVStore, size); err != nil {
		return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
	}

	// A copy left by an earlier run is incomplete: start again
	for _, f := range findCopyFiles(s.copyingVolumes(), name, "") {
		if err := os.Remove(f.path); err != nil {
			return s.processError(rest.NewError(codes.Internal, err.Error()), log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
		}
	}

	jobID := uuid.NewString()

	err := s.startCopy(
		jobID,
		sourcePath,
		filepath.Join(s.copyingVolumes(), copyFileName(name, jobID)),
		throughShadow,
		func(_ context.Context, tmp string) (string, error) {
			vol, err := vhd.InitializeCopy(s.runner, tmp, size)

			if err != nil {
				return "", err
			}

			return filepath.Join(s.PVStore, copyFileName(name, vol.DiskIdentifier)), nil
		},
	)

	if err != nil {
		return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
	}

	s.volumeJobs[name] = jobID

	log.WithField("job_id", jobID).Info(messages.CONTROLLER_VOLUME_COPY_STARTED)

	return copyInProgress(name)
}
