//go:build linux

package driver

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// reservedParameterPrefix marks parameters that belong to the CO.
// external-provisioner removes them, but they are ignored here in case any are passed.
const reservedParameterPrefix = "csi.storage.k8s.io/"

// parseVolumeParameters reads the StorageClass parameters of a CreateVolume request.
// Sizes are in bytes, optionally with a Ki or Mi suffix, such as "4096" or "1Mi".
// vhdType is "dynamic" or "fixed". An unknown parameter is an error.
func parseVolumeParameters(parameters map[string]string) (rest.VolumeOptions, error) {

	var options rest.VolumeOptions

	for name, value := range parameters {

		if strings.HasPrefix(name, reservedParameterPrefix) {
			continue
		}

		var target *int64

		switch name {
		case rest.OptionVhdType:
			fixed, err := rest.ParseVhdType(value)
			if err != nil {
				return rest.VolumeOptions{}, err
			}

			options.Fixed = fixed

			continue
		case rest.OptionBlockSize:
			target = &options.BlockSize
		case rest.OptionLogicalSectorSize:
			target = &options.LogicalSectorSize
		case rest.OptionPhysicalSectorSize:
			target = &options.PhysicalSectorSize
		default:
			return rest.VolumeOptions{}, fmt.Errorf("unknown parameter %q", name)
		}

		size, err := parseSize(value)
		if err != nil {
			return rest.VolumeOptions{}, fmt.Errorf("parameter %q: %w", name, err)
		}

		*target = size
	}

	return options, options.Validate()
}

func parseSize(value string) (int64, error) {

	number, multiplier := value, int64(1)

	switch {
	case strings.HasSuffix(value, "Ki"):
		number, multiplier = strings.TrimSuffix(value, "Ki"), constants.KiB
	case strings.HasSuffix(value, "Mi"):
		number, multiplier = strings.TrimSuffix(value, "Mi"), constants.MiB
	}

	size, err := strconv.ParseInt(number, 10, 32)
	if err != nil || size <= 0 {
		return 0, fmt.Errorf("invalid size %q: use a positive number of bytes, optionally with a Ki or Mi suffix", value)
	}

	return size * multiplier, nil
}
