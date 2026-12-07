package rest

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/google/uuid"
)

const (
	SourceSnapshotID = "sourceSnapshotId"
	SourceVolumeID   = "sourceVolumeId"
)

// VolumeSource is what a new volume is a copy of: a snapshot, a volume, or
// nothing for an empty volume.
type VolumeSource struct {
	SnapshotID string
	VolumeID   string
}

// IsSet reports whether the volume is to be a copy.
func (s VolumeSource) IsSet() bool {
	return s.SnapshotID != "" || s.VolumeID != ""
}

// Query returns the source, if set, as query parameters.
func (s VolumeSource) Query() url.Values {

	q := url.Values{}

	if s.SnapshotID != "" {
		q.Set(SourceSnapshotID, s.SnapshotID)
	}

	if s.VolumeID != "" {
		q.Set(SourceVolumeID, s.VolumeID)
	}

	return q
}

// CreateVolumeQuery returns the query parameters of a create volume request.
func CreateVolumeQuery(options VolumeOptions, source VolumeSource) url.Values {

	q := options.Query()

	for name, values := range source.Query() {
		q[name] = values
	}

	return q
}

// ParseCreateVolumeQuery reads and validates the options and source of a
// create volume request. A copy keeps its source's layout, so options can't
// be given with a source.
func ParseCreateVolumeQuery(q url.Values) (VolumeOptions, VolumeSource, error) {

	var source VolumeSource
	optionQuery := url.Values{}

	for name, values := range q {

		var target *string

		switch name {
		case SourceSnapshotID:
			target = &source.SnapshotID
		case SourceVolumeID:
			target = &source.VolumeID
		default:
			optionQuery[name] = values
			continue
		}

		if len(values) != 1 {
			return VolumeOptions{}, VolumeSource{}, fmt.Errorf("%q must be given once", name)
		}

		if _, err := uuid.Parse(values[0]); err != nil {
			return VolumeOptions{}, VolumeSource{}, fmt.Errorf("%q must be a UUID, got %q", name, values[0])
		}

		*target = values[0]
	}

	options, err := VolumeOptionsFromQuery(optionQuery)

	if err != nil {
		return VolumeOptions{}, VolumeSource{}, err
	}

	if source.SnapshotID != "" && source.VolumeID != "" {
		return VolumeOptions{}, VolumeSource{}, errors.New("a volume can't be a copy of both a snapshot and a volume")
	}

	if source.IsSet() && options != (VolumeOptions{}) {
		return VolumeOptions{}, VolumeSource{}, errors.New("volume options can't be given for a copy, which keeps its source's layout")
	}

	return options, source, nil
}
