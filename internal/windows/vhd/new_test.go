//go:build windows

package vhd

import (
	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

func (s *VHDTestSuite) TestNew() {

	disk, err := New(
		s.runner,
		"pv1",
		s.pvStore,
		10*constants.MiB,
		rest.VolumeOptions{},
	)

	s.Require().NoError(err)
	s.Require().NotNil(disk)
	s.assertDiskExists(disk.Path)
}

func (s *VHDTestSuite) TestNewWithOptions() {

	options := rest.VolumeOptions{
		BlockSize:          constants.MiB,
		LogicalSectorSize:  4096,
		PhysicalSectorSize: 4096,
	}

	disk, err := New(
		s.runner,
		"pv-options",
		s.pvStore,
		10*constants.MiB,
		options,
	)

	s.Require().NoError(err)
	s.Require().NotNil(disk)
	s.assertDiskExists(disk.Path)

	// Get-VHD reports the options under these names
	s.Require().Equal(options.BlockSize, disk.BlockSize)
	s.Require().Equal(options.LogicalSectorSize, disk.LogicalSectorSize)
	s.Require().Equal(options.PhysicalSectorSize, disk.PhysicalSectorSize)
}
