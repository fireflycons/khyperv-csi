//go:build linux

package driver

import (
	"context"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

func (s *driverTestSuite) TestParseVolumeParameters() {

	tests := []struct {
		name       string
		parameters map[string]string
		expected   rest.VolumeOptions
	}{
		{name: "none", parameters: nil, expected: rest.VolumeOptions{}},
		{name: "block size in bytes", parameters: map[string]string{"blockSize": "1048576"}, expected: rest.VolumeOptions{BlockSize: constants.MiB}},
		{name: "block size in Mi", parameters: map[string]string{"blockSize": "256Mi"}, expected: rest.VolumeOptions{BlockSize: 256 * constants.MiB}},
		{name: "block size in Ki", parameters: map[string]string{"blockSize": "1024Ki"}, expected: rest.VolumeOptions{BlockSize: constants.MiB}},
		{
			name:       "sector sizes",
			parameters: map[string]string{"logicalSectorSize": "4096", "physicalSectorSize": "4Ki"},
			expected:   rest.VolumeOptions{LogicalSectorSize: 4096, PhysicalSectorSize: 4096},
		},
		{name: "fixed", parameters: map[string]string{"vhdType": "fixed"}, expected: rest.VolumeOptions{Fixed: true}},
		{name: "dynamic", parameters: map[string]string{"vhdType": "dynamic"}, expected: rest.VolumeOptions{}},
		{
			name:       "reserved parameters are ignored",
			parameters: map[string]string{"csi.storage.k8s.io/fstype": "xfs", "logicalSectorSize": "512"},
			expected:   rest.VolumeOptions{LogicalSectorSize: 512},
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			actual, err := parseVolumeParameters(test.parameters)
			s.Require().NoError(err)
			s.Require().Equal(test.expected, actual)
		})
	}
}

func (s *driverTestSuite) TestParseVolumeParametersRejectsBadInput() {

	tests := map[string]map[string]string{
		"unknown parameter":            {"blocksize": "1Mi"},
		"unknown vhd type":             {"vhdType": "Fixed"},
		"fixed with block size":        {"vhdType": "fixed", "blockSize": "1Mi"},
		"not a number":                 {"blockSize": "big"},
		"decimal quantity":             {"blockSize": "1.5Mi"},
		"unsupported suffix":           {"blockSize": "1M"},
		"zero":                         {"logicalSectorSize": "0"},
		"negative":                     {"logicalSectorSize": "-512"},
		"block size not a power of 2":  {"blockSize": "3Mi"},
		"block size out of range":      {"blockSize": "512Mi"},
		"unsupported sector size":      {"physicalSectorSize": "1024"},
		"logical larger than physical": {"logicalSectorSize": "4096", "physicalSectorSize": "512"},
	}

	for name, parameters := range tests {
		s.Run(name, func() {
			_, err := parseVolumeParameters(parameters)
			s.Require().Error(err)
		})
	}
}

func (s *driverTestSuite) TestCreateVolumePassesParametersToBackend() {

	d, _ := newControllerTestDriver()

	_, err := d.CreateVolume(context.Background(), &csi.CreateVolumeRequest{
		Name:               "pvc-options",
		VolumeCapabilities: []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
		Parameters:         map[string]string{"blockSize": "1Mi", "logicalSectorSize": "4096"},
	})

	s.Require().NoError(err)
	s.Require().Equal(
		rest.VolumeOptions{BlockSize: constants.MiB, LogicalSectorSize: 4096},
		d.hypervClient.(*fakeClient).createVolumeOptions,
	)

	_, err = d.CreateVolume(context.Background(), &csi.CreateVolumeRequest{
		Name:               "pvc-fixed",
		VolumeCapabilities: []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
		Parameters:         map[string]string{"vhdType": "fixed"},
	})

	s.Require().NoError(err)
	s.Require().Equal(
		rest.VolumeOptions{Fixed: true},
		d.hypervClient.(*fakeClient).createVolumeOptions,
	)
}

func (s *driverTestSuite) TestCreateVolumeRejectsBadParameters() {

	d, _ := newControllerTestDriver()

	_, err := d.CreateVolume(context.Background(), &csi.CreateVolumeRequest{
		Name:               "pvc-options",
		VolumeCapabilities: []*csi.VolumeCapability{mountCapability(csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER)},
		Parameters:         map[string]string{"vhdType": "sparse"},
	})

	s.Require().Error(err)
	s.Require().Equal(codes.InvalidArgument, status.Code(err))
}
