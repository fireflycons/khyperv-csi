package rest

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

// Names of the volume options. The same names are used for the StorageClass
// parameters and for the query parameters of the create volume request.
const (
	OptionBlockSize          = "blockSize"
	OptionLogicalSectorSize  = "logicalSectorSize"
	OptionPhysicalSectorSize = "physicalSectorSize"
)

const (
	minBlockSize = constants.MiB
	maxBlockSize = 256 * constants.MiB
)

// VolumeOptions are the VHDX properties that a StorageClass can set when a
// volume is created. All values are in bytes. Zero means Hyper-V's default.
type VolumeOptions struct {
	BlockSize          int64
	LogicalSectorSize  int64
	PhysicalSectorSize int64
}

// Validate checks the options against the values New-VHD accepts for a
// dynamic VHDX.
func (o VolumeOptions) Validate() error {

	if o.BlockSize != 0 && (o.BlockSize < minBlockSize || o.BlockSize > maxBlockSize || o.BlockSize&(o.BlockSize-1) != 0) {
		return fmt.Errorf("%s must be a power of two from 1Mi to 256Mi, got %d", OptionBlockSize, o.BlockSize)
	}

	for name, size := range map[string]int64{
		OptionLogicalSectorSize:  o.LogicalSectorSize,
		OptionPhysicalSectorSize: o.PhysicalSectorSize,
	} {
		if size != 0 && size != 512 && size != 4096 {
			return fmt.Errorf("%s must be 512 or 4096, got %d", name, size)
		}
	}

	if o.LogicalSectorSize != 0 && o.PhysicalSectorSize != 0 && o.LogicalSectorSize > o.PhysicalSectorSize {
		return fmt.Errorf("%s (%d) cannot be larger than %s (%d)",
			OptionLogicalSectorSize, o.LogicalSectorSize, OptionPhysicalSectorSize, o.PhysicalSectorSize)
	}

	return nil
}

// Query returns the options that are set, as query parameters.
func (o VolumeOptions) Query() url.Values {

	q := url.Values{}

	for name, value := range map[string]int64{
		OptionBlockSize:          o.BlockSize,
		OptionLogicalSectorSize:  o.LogicalSectorSize,
		OptionPhysicalSectorSize: o.PhysicalSectorSize,
	} {
		if value != 0 {
			q.Set(name, strconv.FormatInt(value, 10))
		}
	}

	return q
}

// VolumeOptionsFromQuery reads and validates the options in query parameters.
// An unknown parameter is an error.
func VolumeOptionsFromQuery(q url.Values) (VolumeOptions, error) {

	var o VolumeOptions

	for name, values := range q {

		var target *int64

		switch name {
		case OptionBlockSize:
			target = &o.BlockSize
		case OptionLogicalSectorSize:
			target = &o.LogicalSectorSize
		case OptionPhysicalSectorSize:
			target = &o.PhysicalSectorSize
		default:
			return VolumeOptions{}, fmt.Errorf("unknown volume option %q", name)
		}

		if len(values) != 1 {
			return VolumeOptions{}, fmt.Errorf("volume option %q must be given once", name)
		}

		value, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil || value <= 0 {
			return VolumeOptions{}, fmt.Errorf("volume option %q must be a positive integer, got %q", name, values[0])
		}

		*target = value
	}

	return o, o.Validate()
}
