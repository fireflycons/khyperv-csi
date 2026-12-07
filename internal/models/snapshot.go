package models

import "time"

// Snapshot is a finished snapshot, as Get-PVSnapshots returns it.
type Snapshot struct {
	// SnapshotID is the snapshot's own ID, from its file name
	SnapshotID string `json:"SnapshotId"`

	// Name of the snapshot
	Name string `json:"Name"`

	// SourceVolumeID is the DiskIdentifier of the volume the snapshot was taken of
	SourceVolumeID string `json:"SourceVolumeId"`

	// Size in bytes of the source volume when the snapshot was taken
	Size int64 `json:"Size"`

	// CreationTime is when the snapshot's copy started
	CreationTime time.Time `json:"CreationTime"`
}

// Shadow is a VSS shadow copy made for copying one file, as New-PVShadow returns it.
type Shadow struct {
	// ID of the shadow copy
	ID string `json:"Id"`

	// Path of the file inside the shadow copy
	Path string `json:"Path"`
}
