//go:build windows

package vhd

import (
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
)

// ListSnapshots lists the finished snapshots in the snapshot store, or the
// one with the given ID or name if either is set.
func ListSnapshots(runner powershell.Runner, snapshotStore, id, name string) ([]models.Snapshot, error) {

	args := map[string]any{"SnapshotStore": snapshotStore}

	switch {
	case id != "":
		args["Id"] = id
	case name != "":
		args["Name"] = name
	}

	snapshots, err := executeWithReturn(
		runner,
		&[]models.Snapshot{},
		powershell.NewCmdlet("Get-PVSnapshots", args),
	)

	if err != nil {
		return nil, err
	}

	return *snapshots, nil
}

// ConfirmCapacity returns a RESOURCE_EXHAUSTED error unless the store has
// room for a new file of the given size.
func ConfirmCapacity(runner powershell.Runner, pvStore string, bytes int64) error {

	return execute(
		runner,
		powershell.NewCmdlet(
			"Confirm-PVCapacity",
			map[string]any{
				"PVStore": pvStore,
				"Bytes":   bytes,
			},
		),
	)
}

// InitializeCopy gives a copied disk a new DiskIdentifier, and grows it to
// size if it is smaller.
func InitializeCopy(runner powershell.Runner, path string, size int64) (*models.GetVHDResponse, error) {

	return executeWithReturn(
		runner,
		&models.GetVHDResponse{},
		powershell.NewCmdlet(
			"Initialize-PVDiskCopy",
			map[string]any{
				"Path": path,
				"Size": size,
			},
		),
	)
}

// NewShadow makes a VSS shadow copy of the volume holding the file, for
// copying the file as it was at one moment.
func NewShadow(runner powershell.Runner, path, markerDir string) (*models.Shadow, error) {

	return executeWithReturn(
		runner,
		&models.Shadow{},
		powershell.NewCmdlet(
			"New-PVShadow",
			map[string]any{
				"Path":      path,
				"MarkerDir": markerDir,
			},
		),
	)
}

// RemoveShadow deletes a shadow copy made by NewShadow.
func RemoveShadow(runner powershell.Runner, id, markerDir string) error {

	return execute(
		runner,
		powershell.NewCmdlet(
			"Remove-PVShadow",
			map[string]any{
				"Id":        id,
				"MarkerDir": markerDir,
			},
		),
	)
}

// RemoveOrphanShadows deletes the shadow copies left by a service that
// stopped during a copy, and returns their IDs.
func RemoveOrphanShadows(runner powershell.Runner, markerDir string) ([]string, error) {

	removed, err := executeWithReturn(
		runner,
		&[]string{},
		powershell.NewCmdlet(
			"Remove-PVOrphanShadows",
			map[string]any{"MarkerDir": markerDir},
		),
	)

	if err != nil {
		return nil, err
	}

	return *removed, nil
}
