//go:build windows

package vhd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func (s *VHDTestSuite) TestGetVMs() {

	vms, err := GetVMs(s.runner)
	s.Require().NoError(err)
	s.Require().GreaterOrEqual(len(vms.VMs), 1)
}

func (s *VHDTestSuite) TestGetVm() {

	vm, err := GetVM(s.runner, s.vm.ID)
	s.Require().NoError(err)
	s.Require().Equal(s.vm, vm)
}

func (s *VHDTestSuite) TestGetVmMatchesAnyUUIDForm() {

	for _, id := range []string{
		strings.ToUpper(s.vm.ID),
		strings.ToLower(s.vm.ID),
		"{" + s.vm.ID + "}",
	} {
		vm, err := GetVM(s.runner, id)
		s.Require().NoError(err, id)
		s.Require().Equal(s.vm, vm, id)
	}
}

func TestSameUUID(t *testing.T) {

	const id = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

	tests := []struct {
		a, b string
		want bool
	}{
		{a: id, b: id, want: true},
		{a: id, b: strings.ToUpper(id), want: true},
		{a: id, b: "{" + id + "}", want: true},
		{a: id, b: "urn:uuid:" + id, want: true},
		{a: id, b: "0f8fad5b-d9cb-469f-a165-70867728950e", want: false},
		{a: "not-a-uuid", b: "NOT-A-UUID", want: true},
		{a: id, b: "not-a-uuid", want: false},
	}

	for _, test := range tests {
		require.Equal(t, test.want, sameUUID(test.a, test.b), "%s vs %s", test.a, test.b)
	}
}
