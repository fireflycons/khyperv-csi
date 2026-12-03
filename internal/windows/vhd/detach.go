//go:build windows

package vhd

import (
	"errors"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
	"google.golang.org/grpc/codes"
)

// Detach detaches the disk from the VM. It succeeds if the disk or the VM
// no longer exists, as CSI requires of ControllerUnpublishVolume.
func Detach(runner powershell.Runner, store, diskId, nodeId string) error {

	// Get the disk path from the ID
	disk, err := GetByID(runner, store, diskId)
	if err != nil {
		if restErr := (&rest.Error{}); errors.As(err, &restErr) && restErr.Code == codes.NotFound {
			// A deleted disk is not attached to anything.
			return nil
		}

		return err
	}

	if disk == nil {
		return ErrInvalidDiskId
	}

	return execute(
		runner,
		powershell.NewCmdlet(
			"Dismount-PVDisk",
			map[string]any{
				"VMId":     nodeId,
				"DiskPath": disk.Path,
			},
		),
	)
}
