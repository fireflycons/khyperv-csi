//go:build linux

package driver

import (
	"context"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

func snapshotSource(id string) *csi.VolumeContentSource {
	return &csi.VolumeContentSource{
		Type: &csi.VolumeContentSource_Snapshot{
			Snapshot: &csi.VolumeContentSource_SnapshotSource{SnapshotId: id},
		},
	}
}

func volumeContentSource(id string) *csi.VolumeContentSource {
	return &csi.VolumeContentSource{
		Type: &csi.VolumeContentSource_Volume{
			Volume: &csi.VolumeContentSource_VolumeSource{VolumeId: id},
		},
	}
}

func copyRequest(source *csi.VolumeContentSource) *csi.CreateVolumeRequest {
	return &csi.CreateVolumeRequest{
		Name:                "pvc-copy",
		VolumeCapabilities:  []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
		VolumeContentSource: source,
	}
}

func (s *driverTestSuite) TestControllerGetCapabilitiesIncludesClone() {

	d, _ := newControllerTestDriver()

	resp, err := d.ControllerGetCapabilities(context.Background(), &csi.ControllerGetCapabilitiesRequest{})
	s.Require().NoError(err)

	var rpcs []csi.ControllerServiceCapability_RPC_Type
	for _, c := range resp.Capabilities {
		rpcs = append(rpcs, c.GetRpc().GetType())
	}

	s.Require().Contains(rpcs, csi.ControllerServiceCapability_RPC_CLONE_VOLUME)
}

func (s *driverTestSuite) TestCreateVolumeFromSnapshot() {

	d, volID := newControllerTestDriver()
	snap, err := d.CreateSnapshot(context.Background(), &csi.CreateSnapshotRequest{Name: "snap", SourceVolumeId: volID})
	s.Require().NoError(err)

	source := snapshotSource(snap.Snapshot.SnapshotId)
	resp, err := d.CreateVolume(context.Background(), copyRequest(source))

	s.Require().NoError(err)
	s.Require().Equal(source, resp.Volume.ContentSource)
	s.Require().Equal(
		rest.VolumeSource{SnapshotID: snap.Snapshot.SnapshotId},
		d.hypervClient.(*fakeClient).createVolumeSource,
	)
}

func (s *driverTestSuite) TestCreateVolumeFromVolume() {

	d, volID := newControllerTestDriver()

	source := volumeContentSource(volID)
	resp, err := d.CreateVolume(context.Background(), copyRequest(source))

	s.Require().NoError(err)
	s.Require().Equal(source, resp.Volume.ContentSource)
	s.Require().NotEqual(volID, resp.Volume.VolumeId)
	s.Require().Equal(rest.VolumeSource{VolumeID: volID}, d.hypervClient.(*fakeClient).createVolumeSource)
}

func (s *driverTestSuite) TestCreateVolumeFromSourceIgnoresParameters() {

	d, volID := newControllerTestDriver()
	req := copyRequest(volumeContentSource(volID))
	req.Parameters = map[string]string{"blockSize": "1Mi"}

	_, err := d.CreateVolume(context.Background(), req)

	s.Require().NoError(err)
	s.Require().Equal(rest.VolumeOptions{}, d.hypervClient.(*fakeClient).createVolumeOptions)
}

func (s *driverTestSuite) TestCreateVolumeFromMissingSource() {

	d, _ := newControllerTestDriver()

	for name, source := range map[string]*csi.VolumeContentSource{
		"snapshot not a UUID": snapshotSource("snap-1"),
		"missing snapshot":    snapshotSource(uuid.NewString()),
		"volume not a UUID":   volumeContentSource("pvc-1"),
		"missing volume":      volumeContentSource(uuid.NewString()),
	} {
		s.Run(name, func() {
			_, err := d.CreateVolume(context.Background(), copyRequest(source))
			s.Require().Equal(codes.NotFound, status.Code(err), err)
		})
	}
}

func (s *driverTestSuite) TestCreateVolumeSmallerThanSource() {

	d, volID := newControllerTestDriver()
	req := copyRequest(volumeContentSource(volID))
	req.CapacityRange = &csi.CapacityRange{RequiredBytes: constants.DefaultVolumeSizeInBytes / 2}

	_, err := d.CreateVolume(context.Background(), req)

	s.Require().Equal(codes.OutOfRange, status.Code(err), err)
}

func (s *driverTestSuite) TestCreateVolumeReportsACopyInProgress() {

	d, volID := newControllerTestDriver()
	d.hypervClient.(*fakeClient).createVolumeErr = rest.NewError(codes.Aborted, "volume pvc-copy is being written in the background")

	_, err := d.CreateVolume(context.Background(), copyRequest(volumeContentSource(volID)))

	s.Require().Equal(codes.Aborted, status.Code(err), err)
}
