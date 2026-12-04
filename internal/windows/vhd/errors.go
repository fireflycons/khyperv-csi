//go:build windows

package vhd

import "errors"

var ErrInvalidDiskPath = errors.New("invalid disk path")
