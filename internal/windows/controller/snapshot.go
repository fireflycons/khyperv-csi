//go:build windows

// NOTES:
//
// A snapshot is a copy of its source volume's VHDX, taken through a VSS
// shadow copy so that it is the disk as it was at one moment. The copy runs
// in the background (internal/filecopy), so it never holds up other calls.
//
// Files, all under the PV store:
//
//	snapshots\<name>;<id>.vhdx            finished snapshots
//	.copying\snapshots\<name>;<id>.vhdx   snapshots being copied
//	.copying\shadows\<shadow id>          markers for shadow copies in use
//
// A snapshot's ID is derived from its name (snapshotID), because
// csi-snapshotter stores the ID from the first CreateSnapshot call. A call
// retried after a failed copy, or after a restart, starts the copy again under
// the same ID.

package controller

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

const (
	snapshotDir = "snapshots"
	copyingDir  = ".copying"
	shadowDir   = "shadows"

	// maxConcurrentCopies limits copies, to spare the host's disk.
	maxConcurrentCopies = 1

	dirMode os.FileMode = 0o755
)

// snapshotJob is a snapshot whose copy was started by this process.
type snapshotJob struct {
	id             string
	name           string
	sourceVolumeID string
	size           int64
	created        time.Time
}

func (j *snapshotJob) response(ready bool) *rest.GetSnapshotResponse {
	return &rest.GetSnapshotResponse{
		ID:             j.id,
		Name:           j.name,
		SourceVolumeID: j.sourceVolumeID,
		Size:           j.size,
		CreationTime:   j.created,
		ReadyToUse:     ready,
	}
}

func snapshotResponse(snap *models.Snapshot) *rest.GetSnapshotResponse {
	return &rest.GetSnapshotResponse{
		ID:             snap.SnapshotID,
		Name:           snap.Name,
		SourceVolumeID: snap.SourceVolumeID,
		Size:           snap.Size,
		CreationTime:   snap.CreationTime,
		ReadyToUse:     true,
	}
}

func (s *controllerServer) snapshotStore() string {
	return filepath.Join(s.PVStore, snapshotDir)
}

func (s *controllerServer) copyingSnapshots() string {
	return filepath.Join(s.PVStore, copyingDir, snapshotDir)
}

func (s *controllerServer) shadowMarkers() string {
	return filepath.Join(s.PVStore, copyingDir, shadowDir)
}

// CreateSnapshot starts a snapshot of the volume, or reports on the one with
// that name. It returns at once: ReadyToUse is false until the copy is done.
func (s *controllerServer) CreateSnapshot(name, sourceVolumeID string) (*rest.GetSnapshotResponse, error) {

	log := s.log.WithFields(logrus.Fields{
		"snapshot_name":    name,
		"source_volume_id": sourceVolumeID,
		"method":           "create_snapshot",
	})

	log.Debug(messages.CONTROLLER_CREATE_SNAPSHOT)

	s.copyMu.Lock()
	defer s.copyMu.Unlock()

	alreadyExists := func() error {
		log.Error(messages.CONTROLLER_SNAPSHOT_EXISTS)
		return rest.NewError(codes.AlreadyExists, fmt.Sprintf("snapshot %s exists with a different source volume", name))
	}

	// A copy started by this process
	if job, ok := s.snapshotJobs[name]; ok {

		if !strings.EqualFold(job.sourceVolumeID, sourceVolumeID) {
			return nil, alreadyExists()
		}

		status, known := s.copies.Status(job.id)

		if known && status.State == filecopy.Running {
			log.WithField("copied_bytes", status.Copied).Debug(messages.CONTROLLER_SNAPSHOT_COPYING)
			return job.response(false), nil
		}

		delete(s.snapshotJobs, name)
		s.copies.Forget(job.id)

		if known && status.State == filecopy.Failed {
			// Forgotten, so the next call starts again
			return nil, s.processError(
				rest.NewError(codes.Internal, "snapshot copy failed: "+status.Err.Error()),
				log,
				messages.CONTROLLER_CREATE_SNAPSHOT_FAILED,
			)
		}

		// Done: the file is the record from now on
	}

	// A finished snapshot
	done, err := vhd.ListSnapshots(s.runner, s.snapshotStore(), "", name)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_CREATE_SNAPSHOT_FAILED)
	}

	if len(done) > 0 {

		if !strings.EqualFold(done[0].SourceVolumeID, sourceVolumeID) {
			return nil, alreadyExists()
		}

		log.Debug(messages.CONTROLLER_SNAPSHOT_READY)
		return snapshotResponse(&done[0]), nil
	}

	// A new copy
	source, err := vhd.GetByID(s.runner, s.PVStore, sourceVolumeID)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_CREATE_SNAPSHOT_FAILED)
	}

	if err = vhd.ConfirmCapacity(s.runner, s.PVStore, source.FileSize); err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_CREATE_SNAPSHOT_FAILED)
	}

	id := snapshotID(name)

	job := &snapshotJob{
		id:             id,
		name:           name,
		sourceVolumeID: source.DiskIdentifier,
		size:           source.Size,
		created:        time.Now().UTC(),
	}

	fileName := copyFileName(name, id)
	final := filepath.Join(s.snapshotStore(), fileName)

	err = s.startCopy(
		id,
		source.Path,
		filepath.Join(s.copyingSnapshots(), fileName),
		true,
		func(context.Context, string) (string, error) {
			return final, os.MkdirAll(filepath.Dir(final), dirMode)
		},
	)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_CREATE_SNAPSHOT_FAILED)
	}

	s.snapshotJobs[name] = job

	log.WithField("snapshot_id", id).Info(messages.CONTROLLER_SNAPSHOT_STARTED)

	return job.response(false), nil
}

// snapshotIDNamespace is the namespace of the name-based UUIDs of snapshots.
var snapshotIDNamespace = uuid.MustParse("6f1d0c0e-5a8b-4c55-9a0e-2b7f3c9d4e81")

// snapshotID returns the ID of the snapshot with the given name. It is always
// the same for a name, as CSI requires the same name to mean the same
// snapshot.
func snapshotID(name string) string {
	return uuid.NewSHA1(snapshotIDNamespace, []byte(name)).String()
}

// DeleteSnapshot stops the snapshot's copy if one is running, and deletes its
// files. It is not an error if there is no such snapshot.
func (s *controllerServer) DeleteSnapshot(id string) error {

	log := s.log.WithFields(logrus.Fields{
		"snapshot_id": id,
		"method":      "delete_snapshot",
	})

	log.Debug(messages.CONTROLLER_DELETE_SNAPSHOT)

	s.copyMu.Lock()
	defer s.copyMu.Unlock()

	for name, job := range s.snapshotJobs {
		if strings.EqualFold(job.id, id) {
			s.copies.Cancel(job.id)
			delete(s.snapshotJobs, name)
		}
	}

	for _, dir := range []string{s.snapshotStore(), s.copyingSnapshots()} {
		for _, f := range findCopyFiles(dir, "", id) {
			if err := os.Remove(f.path); err != nil && !os.IsNotExist(err) {
				return s.processError(
					rest.NewError(codes.Internal, err.Error()),
					log,
					messages.CONTROLLER_DELETE_SNAPSHOT_FAILED,
				)
			}
		}
	}

	log.Info(messages.CONTROLLER_SNAPSHOT_DELETED)

	return nil
}

// ListSnapshots returns a page of the snapshots, finished and being copied,
// sorted by ID. sourceVolumeID and snapshotID filter the list when set.
func (s *controllerServer) ListSnapshots(maxEntries int32, nextToken, sourceVolumeID, snapshotID string) (*rest.ListSnapshotsResponse, error) {

	log := s.log.WithFields(logrus.Fields{
		"max_entries":        maxEntries,
		"req_starting_token": nextToken,
		"source_volume_id":   sourceVolumeID,
		"snapshot_id":        snapshotID,
		"method":             "list_snapshots",
	})

	log.Debug(messages.CONTROLLER_LIST_SNAPSHOTS)

	s.copyMu.Lock()
	defer s.copyMu.Unlock()

	done, err := vhd.ListSnapshots(s.runner, s.snapshotStore(), snapshotID, "")

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_LIST_SNAPSHOTS_FAILED)
	}

	byID := map[string]*rest.GetSnapshotResponse{}

	for i := range done {
		byID[strings.ToLower(done[i].SnapshotID)] = snapshotResponse(&done[i])
	}

	for _, job := range s.snapshotJobs {

		key := strings.ToLower(job.id)

		if _, ok := byID[key]; ok || (snapshotID != "" && !strings.EqualFold(job.id, snapshotID)) {
			continue
		}

		if status, ok := s.copies.Status(job.id); ok && status.State == filecopy.Running {
			byID[key] = job.response(false)
		}
	}

	snapshots := make([]*rest.GetSnapshotResponse, 0, len(byID))

	for _, snap := range byID {
		if sourceVolumeID == "" || strings.EqualFold(snap.SourceVolumeID, sourceVolumeID) {
			snapshots = append(snapshots, snap)
		}
	}

	slices.SortFunc(snapshots, func(a, b *rest.GetSnapshotResponse) int {
		return cmp.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})

	page, next, err := selectPage(snapshots, maxEntries, nextToken)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_LIST_SNAPSHOTS_FAILED)
	}

	log.Debug(messages.CONTROLLER_SNAPSHOTS_LISTED)

	return &rest.ListSnapshotsResponse{
		Snapshots: page,
		NextToken: next,
	}, nil
}

// startCopy copies the file in the background. With throughShadow, it copies
// through a shadow copy, so that the file is copied as it was at one moment
// while a VM may go on writing to it. The shadow is removed when the copy ends.
func (s *controllerServer) startCopy(id, sourcePath, tmp string, throughShadow bool, after func(context.Context, string) (string, error)) error {

	if !throughShadow {
		return s.copies.Start(filecopy.Job{
			ID:    id,
			Open:  func() (io.ReadCloser, error) { return s.openFile(sourcePath) },
			Tmp:   tmp,
			After: after,
		})
	}

	shadow, err := vhd.NewShadow(s.shadowRunner, sourcePath, s.shadowMarkers())

	if err != nil {
		return err
	}

	removeShadow := func() {
		if rerr := vhd.RemoveShadow(s.shadowRunner, shadow.ID, s.shadowMarkers()); rerr != nil {
			s.log.WithError(rerr).WithField("shadow_id", shadow.ID).Error(messages.CONTROLLER_SHADOW_REMOVE_FAILED)
		}
	}

	err = s.copies.Start(filecopy.Job{
		ID:      id,
		Open:    func() (io.ReadCloser, error) { return s.openFile(shadow.Path) },
		Tmp:     tmp,
		After:   after,
		Cleanup: removeShadow,
	})

	if err != nil {
		removeShadow()
		return err
	}

	return nil
}

// removeLeftoverCopies deletes the partial copies of snapshots and volumes
// that an earlier run of the service left. They can't be resumed: a retried
// call starts its copy again, and a call that is never retried would leave its
// copy for good. Call it only when no copy is running.
func (s *controllerServer) removeLeftoverCopies() {

	var removed []string

	for _, dir := range []string{s.copyingSnapshots(), s.copyingVolumes()} {

		entries, err := os.ReadDir(dir)

		if err != nil {
			// Most likely, no copy has ever been made
			continue
		}

		for _, e := range entries {

			if e.IsDir() {
				continue
			}

			path := filepath.Join(dir, e.Name())

			if err := os.Remove(path); err != nil {
				s.log.WithError(err).WithField("path", path).Warn(messages.CONTROLLER_LEFTOVER_COPY_FAILED)
				continue
			}

			removed = append(removed, path)
		}
	}

	if len(removed) > 0 {
		s.log.WithField("paths", removed).Info(messages.CONTROLLER_LEFTOVER_COPIES)
	}
}

func openFile(path string) (io.ReadCloser, error) {
	return os.Open(path)
}

// copyFile is a file named "<name>;<id>.vhdx".
type copyFile struct {
	path string
	name string
	id   string
}

func copyFileName(name, id string) string {
	return name + ";" + id + ".vhdx"
}

// findCopyFiles returns the files in dir named "<name>;<id>.vhdx" that have
// the given name or ID, ignoring case. A missing directory has none.
func findCopyFiles(dir, name, id string) []copyFile {

	entries, err := os.ReadDir(dir)

	if err != nil {
		return nil
	}

	var found []copyFile

	for _, e := range entries {

		base, isVhdx := strings.CutSuffix(e.Name(), ".vhdx")
		fileName, fileID, isCopy := strings.Cut(base, ";")

		if e.IsDir() || !isVhdx || !isCopy {
			continue
		}

		if (name == "" || strings.EqualFold(fileName, name)) && (id == "" || strings.EqualFold(fileID, id)) {
			found = append(found, copyFile{
				path: filepath.Join(dir, e.Name()),
				name: fileName,
				id:   fileID,
			})
		}
	}

	return found
}

// selectPage returns one page of items, as Select-Page does for volumes. The
// token is the offset of the first item. A token past the end is ABORTED.
func selectPage[T any](items []T, maxEntries int32, nextToken string) (page []T, next string, err error) {

	offset := 0

	if nextToken != "" {
		offset, err = strconv.Atoi(nextToken)

		if err != nil || offset < 0 {
			return nil, "", rest.NewError(codes.Aborted, "invalid starting token")
		}
	}

	if offset > len(items) {
		return nil, "", rest.NewError(codes.Aborted, fmt.Sprintf("starting token %s is past the end of the %d items", nextToken, len(items)))
	}

	end := len(items)

	if maxEntries > 0 {
		end = min(offset+int(maxEntries), len(items))
	}

	if end < len(items) {
		next = strconv.Itoa(end)
	}

	return items[offset:end], next, nil
}
