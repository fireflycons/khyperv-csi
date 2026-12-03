//go:build windows

package vhd

import (
	"path/filepath"
	"regexp"
)

// namePattern is the set of characters allowed in a volume name. Disk files
// are named "<name>;<id>.vhdx", so the name cannot contain ';' or any
// character that is special in a file name or a PowerShell wildcard.
const namePattern = `[A-Za-z0-9._-]+`

var (
	nameRx     = regexp.MustCompile(`^` + namePattern + `$`)
	diskNameRx = regexp.MustCompile(`^(?P<name>` + namePattern + `);(?P<id>[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.vhdx?$`)
)

// IsValidName reports whether name can be used as a volume name.
func IsValidName(name string) bool {
	return nameRx.MatchString(name)
}

func ParseDiskPath(path string) (name, id string, err error) {

	filename := filepath.Base(path)
	matches := diskNameRx.FindStringSubmatch(filename)
	if len(matches) != 3 {
		return "", "", ErrInvalidDiskPath
	}
	return matches[1], matches[2], nil
}
