//go:build windows

package vhd

import (
	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
)

// New creates a new VHD file in the given directory with the given size.
// The filename of the VHD is set to the DiskIdentifier property returned by creation.
// Options that are not set are left to Hyper-V's defaults.
func New(runner powershell.Runner, name, pvStore string, size int64, options rest.VolumeOptions) (*models.GetVHDResponse, error) {

	args := map[string]any{
		"Name":    name,
		"PVStore": pvStore,
		"Size":    size,
		"VHDType": constants.VhdType,
	}

	if options.BlockSize != 0 {
		args["BlockSizeBytes"] = options.BlockSize
	}

	if options.LogicalSectorSize != 0 {
		args["LogicalSectorSizeBytes"] = options.LogicalSectorSize
	}

	if options.PhysicalSectorSize != 0 {
		args["PhysicalSectorSizeBytes"] = options.PhysicalSectorSize
	}

	return executeWithReturn(
		runner,
		&models.GetVHDResponse{},
		powershell.NewCmdlet("New-PVDisk", args),
	)
}
