package rest

import "time"

type GetSnapshotResponse struct {

	// The snapshot ID
	ID string `json:"id"`

	// The name of the snapshot
	Name string `json:"name"`

	// The ID of the volume the snapshot was taken of
	SourceVolumeID string `json:"sourceVolumeId"`

	// Size in bytes of the source volume
	Size int64 `json:"size"`

	// When the snapshot was taken
	CreationTime time.Time `json:"creationTime"`

	// False while the snapshot is being copied
	ReadyToUse bool `json:"readyToUse"`
}

type ListSnapshotsResponse struct {

	// Snapshots, finished or being copied
	Snapshots []*GetSnapshotResponse `json:"snapshots"`

	// If there are more entries in the list, this token can be used to fetch the next set of entries.
	NextToken string `json:"next_token,omitempty"`
}
