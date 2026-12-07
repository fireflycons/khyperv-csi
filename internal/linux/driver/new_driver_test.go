//go:build linux

package driver

import (
	"context"
	"errors"

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/sirupsen/logrus"

	"github.com/fireflycons/hypervcsi/internal/linux/kvp"
)

// staticMetadata is a kvp.MetadataService that returns fixed values.
type staticMetadata map[string]string

var _ kvp.MetadataService = staticMetadata(nil)

func (staticMetadata) IsPresent() bool { return true }

func (m staticMetadata) Find(key string) (string, error) {
	if v, ok := m[key]; ok {
		return v, nil
	}
	return "", errors.New("key not found: " + key)
}

func (m staticMetadata) Read(_ int, key string) (string, error) {
	return m.Find(key)
}

func (s *driverTestSuite) newTestDriver(p *NewDriverParams) *Driver {
	p.Endpoint = "unix:///tmp/test.sock"
	p.URL = "http://localhost:8080/"
	p.LogLevel = logrus.ErrorLevel
	p.Metadata = staticMetadata{
		kvp.VM_NAME_KEY:   "node-1",
		kvp.VM_ID_KEY:     "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		kvp.HOST_NAME_KEY: "hv-host-1.example.com",
	}

	d, err := NewDriver(p)
	s.Require().NoError(err)

	return d
}

func (s *driverTestSuite) TestNewDriverUsesParams() {

	d := s.newTestDriver(&NewDriverParams{
		DefaultVolumesPageSize: 25,
		ValidateAttachment:     true,
		VolumeLimit:            64,
	})

	s.Require().Equal(uint(25), d.defaultVolumesPageSize)
	s.Require().True(d.validateAttachment)
	s.Require().Equal(uint(64), d.volumeLimit)
}

func (s *driverTestSuite) TestNewDriverDefaults() {

	d := s.newTestDriver(&NewDriverParams{})

	s.Require().Equal(uint(defaultVolumesPageSize), d.defaultVolumesPageSize)
	s.Require().False(d.validateAttachment)
	s.Require().Zero(d.volumeLimit)
}

func (s *driverTestSuite) TestNodeGetInfoReportsVolumeLimit() {

	d := s.newTestDriver(&NewDriverParams{VolumeLimit: 64})

	resp, err := d.NodeGetInfo(context.Background(), &csi.NodeGetInfoRequest{})

	s.Require().NoError(err)
	s.Require().Equal(int64(64), resp.MaxVolumesPerNode)
	s.Require().Equal("7c9e6679-7425-40de-944b-e07fc1f90ae7", resp.NodeId)
}

func (s *driverTestSuite) TestNodeGetInfoReportsHostTopology() {

	d := s.newTestDriver(&NewDriverParams{})

	resp, err := d.NodeGetInfo(context.Background(), &csi.NodeGetInfoRequest{})

	s.Require().NoError(err)
	s.Require().Equal(map[string]string{TopologyKeyHost: "hv-host-1.example.com"}, resp.AccessibleTopology.Segments)
}

func (s *driverTestSuite) TestNewDriverRequiresHostName() {

	_, err := NewDriver(&NewDriverParams{
		Endpoint: "unix:///tmp/test.sock",
		URL:      "http://localhost:8080/",
		LogLevel: logrus.ErrorLevel,
		Metadata: staticMetadata{
			kvp.VM_NAME_KEY: "node-1",
			kvp.VM_ID_KEY:   "7c9e6679-7425-40de-944b-e07fc1f90ae7",
		},
	})

	s.Require().ErrorContains(err, "host name")
}
