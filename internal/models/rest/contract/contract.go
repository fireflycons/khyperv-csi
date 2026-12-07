// Package contract holds the REST API contract between the Windows service and
// the in-cluster client: one example request per endpoint, and the response body
// the service sends for it (testdata/*.json).
//
// Both sides test against these cases. The service's tests send each request to
// its real routes and check that the response matches the fixture. The client's
// tests serve the fixtures and check that the client sends exactly the request
// and decodes every field. A change on one side that the other doesn't follow
// fails one of the two.
//
// Only tests import this package.
package contract

import (
	"embed"
	"net/http"
	"path"
	"strconv"
)

// Values used in the example requests and fixtures.
const (
	VolumeName = "pvc-1"
	// VolumeID is a VHD DiskIdentifier, which Hyper-V reports in upper case.
	VolumeID = "0F8FAD5B-D9CB-469F-A165-70867728950E"
	// NodeID is a VM ID, upper-cased to match the node ID read from KVP.
	NodeID = "7C9E6679-7425-40DE-944B-E07FC1F90AE7"
	// MissingVolumeName names a volume that does not exist.
	MissingVolumeName = "pvc-9"

	VolumeSize   int64 = 1073741824
	ExpandedSize int64 = 2147483648
	// FreeSpace is the store's free space reported by Get-PVCapacity.
	FreeSpace int64 = 107374182400
)

// Case is one example call of the REST API.
type Case struct {
	// Name identifies the case in both sides' tests.
	Name string

	// Method is the HTTP method.
	Method string

	// Target is the request path and query exactly as the client sends it.
	Target string

	// Status is the HTTP status the service responds with.
	Status int

	// Fixture is the file in testdata holding the response body, or empty if
	// the response has no body.
	Fixture string
}

// Case names.
const (
	CreateVolume     = "create volume"
	CreateVolumeOpts = "create volume with options"
	GetVolume        = "get volume"
	GetVolumeMissing = "get missing volume"
	DeleteVolume     = "delete volume"
	ExpandVolume     = "expand volume"
	ListVolumes      = "list volumes"
	GetCapacity      = "get capacity"
	PublishVolume    = "publish volume"
	UnpublishVolume  = "unpublish volume"
	ListVMs          = "list vms"
	GetVM            = "get vm"
	HealthCheck      = "health check"
)

// getVolumeFixture is the response body of the cases that return one volume.
const getVolumeFixture = "get_volume.json"

// Cases lists one example call per endpoint, plus an error response.
var Cases = []Case{
	{CreateVolume, http.MethodPost, "/volume/" + VolumeName + "/size/" + strconv.FormatInt(VolumeSize, 10), http.StatusCreated, getVolumeFixture},
	{CreateVolumeOpts, http.MethodPost, "/volume/" + VolumeName + "/size/" + strconv.FormatInt(VolumeSize, 10) + "?blockSize=1048576&logicalSectorSize=4096&physicalSectorSize=4096", http.StatusCreated, getVolumeFixture},
	{GetVolume, http.MethodGet, "/volume/" + VolumeID, http.StatusOK, getVolumeFixture},
	{GetVolumeMissing, http.MethodGet, "/volume/" + MissingVolumeName, http.StatusNotFound, "error_not_found.json"},
	{DeleteVolume, http.MethodDelete, "/volume/" + VolumeID, http.StatusNoContent, ""},
	{ExpandVolume, http.MethodPut, "/volume/" + VolumeID + "/size/" + strconv.FormatInt(ExpandedSize, 10), http.StatusOK, "expand_volume.json"},
	{ListVolumes, http.MethodGet, "/volumes?maxentries=2&nexttoken=", http.StatusOK, "list_volumes.json"},
	{GetCapacity, http.MethodGet, "/capacity", http.StatusOK, "get_capacity.json"},
	{PublishVolume, http.MethodPut, "/attachment/" + NodeID + "/volume/" + VolumeID, http.StatusNoContent, ""},
	{UnpublishVolume, http.MethodDelete, "/attachment/" + NodeID + "/volume/" + VolumeID, http.StatusNoContent, ""},
	{ListVMs, http.MethodGet, "/vms", http.StatusOK, "list_vms.json"},
	{GetVM, http.MethodGet, "/vm?id=" + NodeID, http.StatusOK, "get_vm.json"},
	{HealthCheck, http.MethodGet, "/healthz", http.StatusOK, "healthz.json"},
}

// Lookup returns the case with the given name.
func Lookup(name string) Case {
	for _, c := range Cases {
		if c.Name == name {
			return c
		}
	}

	// An unknown name is a mistake in the calling test.
	panic("contract: no case named " + name)
}

//go:embed testdata/*.json
var fixtures embed.FS

// Body returns the response body of the case, or nil if it has none.
func (c Case) Body() []byte {
	if c.Fixture == "" {
		return nil
	}

	b, err := fixtures.ReadFile(path.Join("testdata", c.Fixture))
	if err != nil {
		// A missing fixture is a mistake in this package.
		panic(err)
	}

	return b
}
