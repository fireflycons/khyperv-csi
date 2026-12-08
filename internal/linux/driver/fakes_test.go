//go:build linux

// The driver end to end functionality is tested by CSI sanity check
// package via Ginkgo
package driver

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kubernetes-csi/csi-test/v5/pkg/sanity"
	"google.golang.org/grpc/codes"
	"k8s.io/mount-utils"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/hyperv"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

type fakeClient struct {
	volumes         map[string]*models.GetVHDResponse
	nodes           map[int]string
	createVolumeErr *rest.Error
	listVolumesErr  *rest.Error

	// The options and source of the last CreateVolume call
	createVolumeOptions rest.VolumeOptions
	createVolumeSource  rest.VolumeSource

	// Snapshots by ID. They are ready at once. Made on first use.
	snapshots map[string]*rest.GetSnapshotResponse
}

// checkSource returns the service's error for a copy of a source that is
// missing, or larger than the new volume.
func (f *fakeClient) checkSource(source rest.VolumeSource, sizeBytes int64) error {

	var (
		sourceSize int64
		found      bool
	)

	switch {
	case source.SnapshotID != "":
		var snap *rest.GetSnapshotResponse
		if snap, found = f.snapshots[source.SnapshotID]; found {
			sourceSize = snap.Size
		}

	case source.VolumeID != "":
		var vol *models.GetVHDResponse
		if vol, found = f.volumes[source.VolumeID]; found {
			sourceSize = vol.Size
		}

	default:
		return nil
	}

	if !found {
		return &rest.Error{Code: codes.NotFound, Message: "volume source not found"}
	}

	if sizeBytes < sourceSize {
		return &rest.Error{Code: codes.OutOfRange, Message: "requested size is smaller than the source's"}
	}

	return nil
}

func (f *fakeClient) CreateSnapshot(_ context.Context, name, sourceVolumeId string) (*rest.GetSnapshotResponse, error) {

	for _, snap := range f.snapshots {
		if snap.Name == name {
			if snap.SourceVolumeID == sourceVolumeId {
				return snap, nil
			}

			return nil, &rest.Error{
				Code:    codes.AlreadyExists,
				Message: "snapshot exists with a different source volume",
			}
		}
	}

	vol, ok := f.volumes[sourceVolumeId]

	if !ok {
		return nil, &rest.Error{
			Code:    codes.NotFound,
			Message: fmt.Sprintf("volume %s not found", sourceVolumeId),
		}
	}

	if f.snapshots == nil {
		f.snapshots = map[string]*rest.GetSnapshotResponse{}
	}

	snap := &rest.GetSnapshotResponse{
		ID:             uuid.NewString(),
		Name:           name,
		SourceVolumeID: sourceVolumeId,
		Size:           vol.Size,
		CreationTime:   time.Now().UTC(),
		ReadyToUse:     true,
	}

	f.snapshots[snap.ID] = snap

	return snap, nil
}

func (f *fakeClient) DeleteSnapshot(_ context.Context, snapshotId string) error {
	delete(f.snapshots, snapshotId)
	return nil
}

// ListSnapshots pages as the service does: sorted by ID, the token being the
// offset of the first entry.
func (f *fakeClient) ListSnapshots(_ context.Context, maxEntries int, nextToken, sourceVolumeId, snapshotId string) (*rest.ListSnapshotsResponse, error) {

	var snapshots []*rest.GetSnapshotResponse

	for _, snap := range f.snapshots {
		if (sourceVolumeId == "" || snap.SourceVolumeID == sourceVolumeId) && (snapshotId == "" || snap.ID == snapshotId) {
			snapshots = append(snapshots, snap)
		}
	}

	slices.SortFunc(snapshots, func(a, b *rest.GetSnapshotResponse) int {
		return strings.Compare(a.ID, b.ID)
	})

	offset := 0

	if nextToken != "" {
		var err error
		if offset, err = strconv.Atoi(nextToken); err != nil || offset < 0 || offset > len(snapshots) {
			return nil, &rest.Error{
				Code:    codes.Aborted,
				Message: "invalid starting token",
			}
		}
	}

	end := len(snapshots)
	if maxEntries > 0 {
		end = min(offset+maxEntries, len(snapshots))
	}

	resp := &rest.ListSnapshotsResponse{Snapshots: snapshots[offset:end]}
	if end < len(snapshots) {
		resp.NextToken = strconv.Itoa(end)
	}

	return resp, nil
}

var _ hyperv.Client = (*fakeClient)(nil)

func (*fakeClient) HealthCheck(context.Context) (*rest.HealthyResponse, error) {
	return &rest.HealthyResponse{
		Status: "ok",
	}, nil
}

func (f *fakeClient) ListVolumes(_ context.Context, maxEntries int, nextToken string) (*rest.ListVolumesResponse, error) {

	if f.listVolumesErr != nil {
		return nil, f.listVolumesErr
	}

	if nextToken != "" {
		// Validate nextToken. The powershell expects an integer
		if _, err := strconv.Atoi(nextToken); err != nil {
			return nil, &rest.Error{
				Code:    codes.Aborted,
				Message: "Invalid starting token",
			}
		}
	}
	var volumes []*models.GetVHDResponse

	for _, vol := range f.volumes {
		volumes = append(volumes, vol)
	}

	if maxEntries > 0 {
		chunkSize := maxEntries
		nextToken := ""
		if len(volumes) < maxEntries {
			chunkSize = len(volumes)
			nextToken = strconv.Itoa(maxEntries)
		}

		return &rest.ListVolumesResponse{
			Volumes:   volumes[:chunkSize],
			NextToken: nextToken,
		}, nil
	}

	return &rest.ListVolumesResponse{
		Volumes:   volumes,
		NextToken: "",
	}, nil
}

func (f *fakeClient) CreateVolume(_ context.Context, name string, sizeBytes int64, options rest.VolumeOptions, source rest.VolumeSource) (*rest.GetVolumeResponse, error) {

	f.createVolumeOptions = options
	f.createVolumeSource = source

	if f.createVolumeErr != nil {
		return nil, f.createVolumeErr
	}

	// Idempotency check
	// Since CreateVolume doesn't know the ID before the backend is called
	// this check needs to be done here.
	for _, v := range f.volumes {
		if v.Name == name {
			if v.Size == sizeBytes {
				return volumeResponseFromVHD(v), nil
			}
			// Same name, different size is an error
			return nil, &rest.Error{
				Code:    codes.AlreadyExists,
				Message: "volume exists with different properties",
			}
		}
	}

	// A copy is made at once, unlike the service's
	if err := f.checkSource(source, sizeBytes); err != nil {
		return nil, err
	}

	newId := uuid.NewString()
	path := fmt.Sprintf("c:\\disks\\%s;%s.vhdx", randString(8), newId)

	vol := &models.GetVHDResponse{
		Name:           name,
		Size:           sizeBytes,
		DiskIdentifier: newId,
		Path:           path,
	}

	f.volumes[newId] = vol

	return volumeResponseFromVHD(vol), nil
}

func volumeResponseFromVHD(vol *models.GetVHDResponse) *rest.GetVolumeResponse {
	return &rest.GetVolumeResponse{
		Name: vol.Name,
		ID:   vol.DiskIdentifier,
		Size: vol.Size,
	}
}

func (f *fakeClient) DeleteVolume(_ context.Context, volumeId string) error {
	// The service refuses an ID that isn't a UUID.
	if _, err := uuid.Parse(volumeId); err != nil {
		return &rest.Error{
			Code:    codes.InvalidArgument,
			Message: fmt.Sprintf("invalid volume ID %q: must be a UUID", volumeId),
		}
	}
	delete(f.volumes, volumeId)
	return nil
}

func (f *fakeClient) GetVolume(_ context.Context, volumeId string) (*rest.GetVolumeResponse, error) {

	if v, ok := f.volumes[volumeId]; ok {
		return &rest.GetVolumeResponse{
			Name: v.Name,
			ID:   v.DiskIdentifier,
			Size: v.Size,
		}, nil
	} else {
		return nil, &rest.Error{
			Code:    codes.NotFound,
			Message: fmt.Sprintf("volume %s not found", volumeId),
		}
	}
}

func (*fakeClient) GetCapacity(_ context.Context) (*rest.GetCapacityResponse, error) {
	return &rest.GetCapacityResponse{
		AvailableCapacity: constants.TiB,
		MinimumVolumeSize: constants.MinimumVolumeSizeInBytes,
	}, nil
}

func (f *fakeClient) PublishVolume(_ context.Context, volumeId, nodeId string) error {

	v, ok := f.volumes[volumeId]

	if !ok {
		// TODO - Check return of Add-VMHardDiskDrive when disk not found
		return &rest.Error{
			Code:    codes.NotFound,
			Message: fmt.Sprintf("volume %s not found", volumeId),
		}
	}

	// Idempotency check
	// TODO - In the controller, not here
	if v.Host != nil && *v.Host == nodeId {
		return nil
	}

	if v.Host == nil {
		v.Host = &nodeId
		return nil
	}

	return &rest.Error{
		Code:    codes.FailedPrecondition,
		Message: "The disk is already connected",
	}
}

func (f *fakeClient) UnpublishVolume(ctx context.Context, volumeId, nodeId string) error {

	if v, ok := f.volumes[volumeId]; ok {
		v.Host = nil
	}

	return nil
}

func (f *fakeClient) ExpandVolume(ctx context.Context, volumeId string, size int64) (*rest.ExpandVolumeResponse, error) {

	if v, ok := f.volumes[volumeId]; ok {

		return &rest.ExpandVolumeResponse{
			CapacityBytes:         size,
			NodeExpansionRequired: v.Size < size,
		}, nil
	}

	return nil, &rest.Error{
		Code:    codes.NotFound,
		Message: "The disk is not found",
	}
}

func (f *fakeClient) GetVm(_ context.Context, nodeId string) (*rest.GetVMResponse, error) {

	for _, n := range f.nodes {
		if strings.EqualFold(n, nodeId) {
			return &rest.GetVMResponse{
				ID: nodeId,
			}, nil
		}
	}

	return nil, &rest.Error{
		Code:    codes.NotFound,
		Message: "Node not found",
	}
}

func (f *fakeClient) ListVms(_ context.Context) (*rest.ListVMResponse, error) {
	vms := make([]*rest.GetVMResponse, 0, len(f.nodes))

	for _, n := range f.nodes {
		vms = append(vms, &rest.GetVMResponse{ID: n})
	}

	return &rest.ListVMResponse{
		VMs: vms,
	}, nil
}

func randString(n int) string {
	const letterBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	b := make([]byte, n)
	for i := range b {
		//nolint:gosec // crypto-random is not required for this
		b[i] = letterBytes[rand.Intn(len(letterBytes))]
	}
	return string(b)
}

type fakeMounter struct {
	mounted   map[string]string
	rescanned []string
	rescanErr error
}

var _ Mounter = (*fakeMounter)(nil)

func (*fakeMounter) Format(source, fsType string) error {
	return nil
}

func (f *fakeMounter) Mount(source, target, fsType string, options ...string) error {
	f.mounted[target] = source
	return nil
}

func (f *fakeMounter) Unmount(target string) error {
	delete(f.mounted, target)
	return nil
}

func (f *fakeMounter) GetDeviceName(_ mount.Interface, mountPath string) (string, error) {
	if _, ok := f.mounted[mountPath]; ok {
		return "/mnt/sda1", nil
	}

	return "", nil
}

func (*fakeMounter) IsAttached(source string) error {
	return nil
}

func (f *fakeMounter) RescanDevice(device string) error {
	f.rescanned = append(f.rescanned, device)
	return f.rescanErr
}

func (*fakeMounter) IsFormatted(source string) (bool, error) {
	return true, nil
}
func (f *fakeMounter) IsMounted(target string) (bool, error) {
	_, ok := f.mounted[target]
	return ok, nil
}

func (f *fakeMounter) checkMountPath(path string) (sanity.PathKind, error) {
	isMounted, err := f.IsMounted(path)
	if err != nil {
		return "", err
	}
	if isMounted {
		return sanity.PathIsDir, nil
	}
	return sanity.PathIsNotFound, nil
}

func (*fakeMounter) GetStatistics(volumePath string) (volumeStatistics, error) {
	return volumeStatistics{
		availableBytes: 3 * constants.GiB,
		totalBytes:     10 * constants.GiB,
		usedBytes:      7 * constants.GiB,

		availableInodes: 3000,
		totalInodes:     10000,
		usedInodes:      7000,
	}, nil
}

func (*fakeMounter) IsBlockDevice(volumePath string) (bool, error) {
	return false, nil
}
