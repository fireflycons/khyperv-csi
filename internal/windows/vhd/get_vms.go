//go:build windows

package vhd

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
)

// GetVMs lists all the VMs defined by Hyper-V
func GetVMs(runner powershell.Runner) (*rest.ListVMResponse, error) {

	vms, err := executeWithReturn(
		runner,
		&rest.ListVMResponse{},
		powershell.NewCmdlet(
			"Get-PVVirtualMachines",
			nil,
		),
	)

	if err != nil {
		return nil, err
	}

	return vms, nil
}

// sameUUID reports whether a and b are the same UUID in any form uuid.Parse accepts
// (braces, urn: prefix, any case). Values that don't parse are compared case-insensitively.
func sameUUID(a, b string) bool {
	ua, errA := uuid.Parse(a)
	ub, errB := uuid.Parse(b)
	if errA != nil || errB != nil {
		return strings.EqualFold(a, b)
	}
	return ua == ub
}

// GetVM gets a virtual machine by ID
func GetVM(runner powershell.Runner, id string) (*rest.GetVMResponse, error) {

	vms, err := executeWithReturn(
		runner,
		&rest.ListVMResponse{},
		powershell.NewCmdlet(
			"Get-PVVirtualMachines",
			nil,
		),
	)

	if err != nil {
		return nil, err
	}

	for _, vm := range vms.VMs {
		if sameUUID(vm.ID, id) {
			return vm, nil
		}
	}

	return nil, &rest.Error{
		Code:    codes.NotFound,
		Message: fmt.Sprintf("VM %s not found", id),
	}
}
