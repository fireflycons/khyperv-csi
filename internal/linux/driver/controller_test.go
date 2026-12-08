//go:build linux

package driver

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
)

// newControllerTestDriver returns a driver backed by a fakeClient holding one volume, and that volume's ID.
func newControllerTestDriver() (d *Driver, volID string) {
	logger := logrus.New()
	logger.Out = io.Discard

	volID = uuid.NewString()

	d = &Driver{
		log: logger.WithField("test", true),
		hypervClient: &fakeClient{
			volumes: map[string]*models.GetVHDResponse{
				volID: {
					Name:           "pvc-test",
					DiskIdentifier: volID,
					Size:           constants.DefaultVolumeSizeInBytes,
				},
			},
		},
	}

	return d, volID
}

func mountCapability(mode csi.VolumeCapability_AccessMode_Mode) *csi.VolumeCapability {
	return &csi.VolumeCapability{
		AccessType: &csi.VolumeCapability_Mount{Mount: &csi.VolumeCapability_MountVolume{}},
		AccessMode: &csi.VolumeCapability_AccessMode{Mode: mode},
	}
}

func (s *driverTestSuite) TestValidateVolumeCapabilitiesConfirmsSupported() {
	d, volID := newControllerTestDriver()
	caps := []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)}

	resp, err := d.ValidateVolumeCapabilities(context.Background(), &csi.ValidateVolumeCapabilitiesRequest{
		VolumeId:           volID,
		VolumeCapabilities: caps,
	})

	s.Require().NoError(err)
	s.Require().NotNil(resp.Confirmed)
	s.Require().Equal(caps, resp.Confirmed.VolumeCapabilities)
	s.Require().Empty(resp.Message)
}

func (s *driverTestSuite) TestValidateVolumeCapabilitiesRejectsUnsupported() {
	tests := []struct {
		name string
		cap  *csi.VolumeCapability
		msg  string
	}{
		{
			name: "access mode",
			cap:  mountCapability(csi.VolumeCapability_AccessMode_MULTI_NODE_MULTI_WRITER),
			msg:  "unsupported access mode MULTI_NODE_MULTI_WRITER",
		},
		{
			name: "access type",
			cap: &csi.VolumeCapability{
				AccessMode: supportedAccessMode,
			},
			msg: "unsupported access type",
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			d, volID := newControllerTestDriver()

			resp, err := d.ValidateVolumeCapabilities(context.Background(), &csi.ValidateVolumeCapabilitiesRequest{
				VolumeId:           volID,
				VolumeCapabilities: []*csi.VolumeCapability{test.cap},
			})

			s.Require().NoError(err)
			s.Require().Nil(resp.Confirmed)
			s.Require().Contains(resp.Message, test.msg)
		})
	}
}

func (s *driverTestSuite) TestValidateVolumeCapabilitiesInvalidArguments() {
	d, volID := newControllerTestDriver()

	tests := []struct {
		name string
		req  *csi.ValidateVolumeCapabilitiesRequest
		msg  string
	}{
		{
			name: "missing volume id",
			req: &csi.ValidateVolumeCapabilitiesRequest{
				VolumeCapabilities: []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
			},
			msg: "ValidateVolumeCapabilities",
		},
		{
			name: "missing capabilities",
			req:  &csi.ValidateVolumeCapabilitiesRequest{VolumeId: volID},
			msg:  "Volume Capabilities must be provided",
		},
		{
			name: "empty capabilities",
			req:  &csi.ValidateVolumeCapabilitiesRequest{VolumeId: volID, VolumeCapabilities: []*csi.VolumeCapability{}},
			msg:  "Volume Capabilities must be provided",
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			_, err := d.ValidateVolumeCapabilities(context.Background(), test.req)
			s.Require().Equal(codes.InvalidArgument, status.Code(err))
			s.Require().Contains(err.Error(), test.msg)
		})
	}
}

func (s *driverTestSuite) TestValidateVolumeCapabilitiesVolumeNotFound() {
	d, _ := newControllerTestDriver()

	_, err := d.ValidateVolumeCapabilities(context.Background(), &csi.ValidateVolumeCapabilitiesRequest{
		VolumeId:           uuid.NewString(),
		VolumeCapabilities: []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
	})

	s.Require().Equal(codes.NotFound, status.Code(err))
}

func (s *driverTestSuite) TestControllerExpandVolumeRequiresCapacityRange() {
	d, volID := newControllerTestDriver()

	s.Require().NotPanics(func() {
		_, err := d.ControllerExpandVolume(context.Background(), &csi.ControllerExpandVolumeRequest{
			VolumeId: volID,
		})
		s.Require().Equal(codes.InvalidArgument, status.Code(err))
	})
}

// TestDeleteVolumeMalformedID: an ID that isn't a UUID can't name a volume,
// so deleting it succeeds, as for any volume that doesn't exist.
func (s *driverTestSuite) TestDeleteVolumeMalformedID() {
	d, volID := newControllerTestDriver()

	_, err := d.DeleteVolume(context.Background(), &csi.DeleteVolumeRequest{VolumeId: "fake-vol-id"})

	s.Require().NoError(err)
	s.Require().Contains(d.hypervClient.(*fakeClient).volumes, volID)
}

// TestControllerPublishVolumeInvalidArguments: a missing argument is reported
// as InvalidArgument even when the volume ID names no volume.
func (s *driverTestSuite) TestControllerPublishVolumeInvalidArguments() {
	d, _ := newControllerTestDriver()
	capability := mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)

	tests := []struct {
		name string
		req  *csi.ControllerPublishVolumeRequest
		msg  string
	}{
		{
			name: "missing node id",
			req:  &csi.ControllerPublishVolumeRequest{VolumeId: "id", VolumeCapability: capability},
			msg:  "node ID must be provided",
		},
		{
			name: "missing capability",
			req:  &csi.ControllerPublishVolumeRequest{VolumeId: "id", NodeId: uuid.NewString()},
			msg:  "Volume capability must be provided",
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			_, err := d.ControllerPublishVolume(context.Background(), test.req)
			s.Require().Equal(codes.InvalidArgument, status.Code(err))
			s.Require().Contains(err.Error(), test.msg)
		})
	}
}

func TestExtractStorage(t *testing.T) {

	logBuf := &strings.Builder{}
	logger := logrus.New()
	logger.Out = logBuf

	d := &Driver{
		log: logger.WithField("test", true),
	}

	requested := int64(constants.MiB * 25)

	actual, err := d.extractStorage(&csi.CapacityRange{
		RequiredBytes: requested,
		LimitBytes:    constants.MaximumVolumeSizeInBytes,
	})

	require.NoError(t, err)
	require.Equal(t, requested, actual)
}

func (s *driverTestSuite) TestListVolumesReportsPublishedNodeIds() {
	logger := logrus.New()
	logger.Out = io.Discard

	attachedID := uuid.NewString()
	detachedID := uuid.NewString()
	host := "7c9e6679-7425-40de-944b-e07fc1f90ae7"

	d := &Driver{
		log: logger.WithField("test", true),
		hypervClient: &fakeClient{
			volumes: map[string]*models.GetVHDResponse{
				attachedID: {Name: "attached", DiskIdentifier: attachedID, Size: constants.GiB, Host: &host},
				detachedID: {Name: "detached", DiskIdentifier: detachedID, Size: constants.GiB},
			},
		},
	}

	resp, err := d.ListVolumes(context.Background(), &csi.ListVolumesRequest{})
	s.Require().NoError(err)
	s.Require().Len(resp.Entries, 2)

	published := map[string][]string{}
	for _, e := range resp.Entries {
		s.Require().NotNil(e.Status, "volume %s has no status", e.Volume.VolumeId)
		published[e.Volume.VolumeId] = e.Status.PublishedNodeIds
	}

	s.Require().Equal([]string{"7C9E6679-7425-40DE-944B-E07FC1F90AE7"}, published[attachedID])
	s.Require().Empty(published[detachedID])
}

func TestNodeIDFromVMId(t *testing.T) {
	tests := []struct {
		vmID     string
		expected string
	}{
		{vmID: "7c9e6679-7425-40de-944b-e07fc1f90ae7", expected: "7C9E6679-7425-40DE-944B-E07FC1F90AE7"},
		{vmID: "7C9E6679-7425-40DE-944B-E07FC1F90AE7", expected: "7C9E6679-7425-40DE-944B-E07FC1F90AE7"},
		{vmID: "{7c9e6679-7425-40de-944b-e07fc1f90ae7}", expected: "7C9E6679-7425-40DE-944B-E07FC1F90AE7"},
		{vmID: "not-a-uuid", expected: "not-a-uuid"},
	}

	for _, test := range tests {
		t.Run(test.vmID, func(t *testing.T) {
			require.Equal(t, test.expected, nodeIDFromVMId(test.vmID))
		})
	}
}
