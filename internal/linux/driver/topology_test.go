//go:build linux

package driver

import (
	"context"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

const testHostName = "hv-host-1.example.com"

func hostTopology(host string) *csi.Topology {
	return &csi.Topology{Segments: map[string]string{TopologyKeyHost: host}}
}

func newTopologyTestDriver() *Driver {
	d, _ := newControllerTestDriver()
	d.hostName = testHostName
	return d
}

func createVolumeRequest(requirements *csi.TopologyRequirement) *csi.CreateVolumeRequest {
	return &csi.CreateVolumeRequest{
		Name:                      "pvc-topology",
		VolumeCapabilities:        []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
		AccessibilityRequirements: requirements,
	}
}

func (s *driverTestSuite) TestGetPluginCapabilitiesIncludesTopology() {

	d := newTopologyTestDriver()

	resp, err := d.GetPluginCapabilities(context.Background(), &csi.GetPluginCapabilitiesRequest{})
	s.Require().NoError(err)

	var services []csi.PluginCapability_Service_Type
	for _, c := range resp.Capabilities {
		if svc := c.GetService(); svc != nil {
			services = append(services, svc.Type)
		}
	}

	s.Require().Contains(services, csi.PluginCapability_Service_VOLUME_ACCESSIBILITY_CONSTRAINTS)
}

func (s *driverTestSuite) TestControllerGetCapabilitiesIncludesGetCapacity() {

	d := newTopologyTestDriver()

	resp, err := d.ControllerGetCapabilities(context.Background(), &csi.ControllerGetCapabilitiesRequest{})
	s.Require().NoError(err)

	var rpcs []csi.ControllerServiceCapability_RPC_Type
	for _, c := range resp.Capabilities {
		rpcs = append(rpcs, c.GetRpc().GetType())
	}

	s.Require().Contains(rpcs, csi.ControllerServiceCapability_RPC_GET_CAPACITY)
}

func (s *driverTestSuite) TestCreateVolumeReturnsHostTopology() {

	d := newTopologyTestDriver()

	resp, err := d.CreateVolume(context.Background(), createVolumeRequest(nil))

	s.Require().NoError(err)
	s.Require().Len(resp.Volume.AccessibleTopology, 1)
	s.Require().Equal(map[string]string{TopologyKeyHost: testHostName}, resp.Volume.AccessibleTopology[0].Segments)
}

func (s *driverTestSuite) TestCreateVolumeAcceptsRequisiteIncludingThisHost() {

	d := newTopologyTestDriver()

	_, err := d.CreateVolume(context.Background(), createVolumeRequest(&csi.TopologyRequirement{
		Requisite: []*csi.Topology{hostTopology("other-host"), hostTopology(testHostName)},
		Preferred: []*csi.Topology{hostTopology("other-host")},
	}))

	s.Require().NoError(err)
}

func (s *driverTestSuite) TestCreateVolumeRejectsRequisiteOfAnotherHost() {

	d := newTopologyTestDriver()

	_, err := d.CreateVolume(context.Background(), createVolumeRequest(&csi.TopologyRequirement{
		Requisite: []*csi.Topology{hostTopology("other-host")},
	}))

	s.Require().Equal(codes.ResourceExhausted, status.Code(err))
}

func (s *driverTestSuite) TestGetCapacityOfThisHost() {

	d := newTopologyTestDriver()

	// The fake client reports 1 TiB available
	resp, err := d.GetCapacity(context.Background(), &csi.GetCapacityRequest{
		AccessibleTopology: hostTopology(testHostName),
	})

	s.Require().NoError(err)
	s.Require().Equal(int64(constants.TiB), resp.AvailableCapacity)

	// Capped at the available capacity, which is less than the 2 TiB limit
	s.Require().Equal(int64(constants.TiB), resp.MaximumVolumeSize.GetValue())
}

func (s *driverTestSuite) TestGetCapacityOfAnotherHostIsZero() {

	d := newTopologyTestDriver()

	resp, err := d.GetCapacity(context.Background(), &csi.GetCapacityRequest{
		AccessibleTopology: hostTopology("other-host"),
	})

	s.Require().NoError(err)
	s.Require().Zero(resp.AvailableCapacity)
}
