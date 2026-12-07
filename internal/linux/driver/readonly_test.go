//go:build linux

package driver

import (
	"context"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/google/uuid"
)

// TestControllerPublishVolumeReadOnly: Hyper-V attaches the VHDX as usual,
// and the node mounts it read-only.
func (s *driverTestSuite) TestControllerPublishVolumeReadOnly() {

	d, volID := newControllerTestDriver()
	nodeID := uuid.NewString()
	d.hypervClient.(*fakeClient).nodes = map[int]string{1: nodeID}

	resp, err := d.ControllerPublishVolume(context.Background(), &csi.ControllerPublishVolumeRequest{
		VolumeId:         volID,
		NodeId:           nodeID,
		VolumeCapability: mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER),
		Readonly:         true,
	})

	s.Require().NoError(err)
	s.Require().NotEmpty(resp.PublishContext)
	s.Require().Equal(nodeID, *d.hypervClient.(*fakeClient).volumes[volID].Host)
}
