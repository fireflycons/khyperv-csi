package hyperv

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/models/rest/contract"
)

const contractApiKey = "contract-test-key"

// contractServer serves the response of one contract case at a time, and
// only to the exact request of that case.
type contractServer struct {
	mu       sync.Mutex
	expected contract.Case
	mismatch string
}

func (cs *contractServer) expect(c contract.Case) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.expected, cs.mismatch = c, ""
}

func (cs *contractServer) lastMismatch() string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.mismatch
}

func (cs *contractServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	want, err := url.Parse(cs.expected.Target)
	if err != nil {
		panic(err)
	}

	switch {
	case r.Method != cs.expected.Method || r.URL.Path != want.Path || !reflect.DeepEqual(r.URL.Query(), want.Query()):
		cs.mismatch = fmt.Sprintf("client sent %s %s, contract has %s %s", r.Method, r.URL.RequestURI(), cs.expected.Method, cs.expected.Target)
	case r.Header.Get(constants.ApiKeyHeader) != contractApiKey:
		cs.mismatch = "client did not send the API key"
	}

	if cs.mismatch != "" {
		// A status the client maps to an error, so the call fails too.
		http.Error(w, cs.mismatch, http.StatusTeapot)
		return
	}

	body := cs.expected.Body()
	if body != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}

	w.WriteHeader(cs.expected.Status)
	_, _ = w.Write(body)
}

// TestContract runs the real client against the service's responses from the
// contract fixtures, which the service's tests check it sends
// (internal/windows/controller/contract_test.go).
func (s *ClientTestSuite) TestContract() {

	cs := &contractServer{}
	server := httptest.NewServer(cs)
	defer server.Close()

	c, err := NewClient(server.URL+"/", server.Client(), contractApiKey, nil)
	s.Require().NoError(err)

	host := contract.NodeID
	vol := &rest.GetVolumeResponse{Name: contract.VolumeName, ID: contract.VolumeID, Size: contract.VolumeSize}
	vm1 := &rest.GetVMResponse{Name: "node-1", ID: contract.NodeID, Path: `C:\ProgramData\Microsoft\Windows\Hyper-V`, Generation: 2}

	snapshotTime, err := time.Parse(time.RFC3339Nano, contract.SnapshotTime)
	s.Require().NoError(err)

	snapshot := &rest.GetSnapshotResponse{
		ID:             contract.SnapshotID,
		Name:           contract.SnapshotName,
		SourceVolumeID: contract.VolumeID,
		Size:           contract.VolumeSize,
		CreationTime:   snapshotTime,
		ReadyToUse:     true,
	}

	copying := rest.NewError(codes.Aborted, "volume "+contract.VolumeName+" is being written in the background")

	// Each case's client call, the response type the client decodes the body
	// into, and the result the call must return.
	calls := map[string]struct {
		call     func(context.Context) (any, error)
		decodeAs any
		want     any
	}{
		contract.CreateVolume: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateVolume(ctx, contract.VolumeName, contract.VolumeSize, rest.VolumeOptions{}, rest.VolumeSource{})
			},
			decodeAs: rest.GetVolumeResponse{},
			want:     vol,
		},
		contract.CreateVolumeOpts: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateVolume(ctx, contract.VolumeName, contract.VolumeSize, rest.VolumeOptions{
					BlockSize:          constants.MiB,
					LogicalSectorSize:  4096,
					PhysicalSectorSize: 4096,
				}, rest.VolumeSource{})
			},
			decodeAs: rest.GetVolumeResponse{},
			want:     vol,
		},
		contract.GetVolume: {
			call:     func(ctx context.Context) (any, error) { return c.GetVolume(ctx, contract.VolumeID) },
			decodeAs: rest.GetVolumeResponse{},
			want:     vol,
		},
		contract.GetVolumeMissing: {
			call:     func(ctx context.Context) (any, error) { return c.GetVolume(ctx, contract.MissingVolumeName) },
			decodeAs: rest.Error{},
			want:     rest.NewError(codes.NotFound, "exit status 1: NOT_FOUND : Disk pvc-9 not found"),
		},
		contract.DeleteVolume: {
			call: func(ctx context.Context) (any, error) { return nil, c.DeleteVolume(ctx, contract.VolumeID) },
		},
		contract.ExpandVolume: {
			call: func(ctx context.Context) (any, error) {
				return c.ExpandVolume(ctx, contract.VolumeID, contract.ExpandedSize)
			},
			decodeAs: rest.ExpandVolumeResponse{},
			want:     &rest.ExpandVolumeResponse{CapacityBytes: contract.ExpandedSize, NodeExpansionRequired: true},
		},
		contract.ListVolumes: {
			call:     func(ctx context.Context) (any, error) { return c.ListVolumes(ctx, 2, "") },
			decodeAs: rest.ListVolumesResponse{},
			want: &rest.ListVolumesResponse{
				Volumes: []*models.GetVHDResponse{
					{
						Path:           `C:\Kubernetes Persistent Volumes\pvc-1;0F8FAD5B-D9CB-469F-A165-70867728950E.vhdx`,
						Name:           contract.VolumeName,
						Size:           contract.VolumeSize,
						DiskIdentifier: contract.VolumeID,
						Host:           &host,
					},
					{
						Path:           `C:\Kubernetes Persistent Volumes\pvc-2;3F2504E0-4F89-11D3-9A0C-0305E82C3301.vhdx`,
						Name:           "pvc-2",
						Size:           contract.ExpandedSize,
						DiskIdentifier: "3F2504E0-4F89-11D3-9A0C-0305E82C3301",
					},
				},
				NextToken: "2",
			},
		},
		contract.GetCapacity: {
			call:     func(ctx context.Context) (any, error) { return c.GetCapacity(ctx) },
			decodeAs: rest.GetCapacityResponse{},
			want:     &rest.GetCapacityResponse{AvailableCapacity: contract.FreeSpace, MinimumVolumeSize: constants.MinimumVolumeSizeInBytes},
		},
		contract.PublishVolume: {
			call: func(ctx context.Context) (any, error) {
				return nil, c.PublishVolume(ctx, contract.VolumeID, contract.NodeID)
			},
		},
		contract.UnpublishVolume: {
			call: func(ctx context.Context) (any, error) {
				return nil, c.UnpublishVolume(ctx, contract.VolumeID, contract.NodeID)
			},
		},
		contract.ListVMs: {
			call:     func(ctx context.Context) (any, error) { return c.ListVms(ctx) },
			decodeAs: rest.ListVMResponse{},
			want: &rest.ListVMResponse{VMs: []*rest.GetVMResponse{
				vm1,
				{Name: "node-2", ID: "3F2504E0-4F89-11D3-9A0C-0305E82C3301", Path: `C:\ProgramData\Microsoft\Windows\Hyper-V`, Generation: 1},
			}},
		},
		contract.GetVM: {
			call:     func(ctx context.Context) (any, error) { return c.GetVm(ctx, contract.NodeID) },
			decodeAs: rest.GetVMResponse{},
			want:     vm1,
		},
		contract.HealthCheck: {
			call:     func(ctx context.Context) (any, error) { return c.HealthCheck(ctx) },
			decodeAs: rest.HealthyResponse{},
			want:     &rest.HealthyResponse{Status: "ok"},
		},
		contract.CreateSnapshot: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateSnapshot(ctx, contract.SnapshotName, contract.VolumeID)
			},
			decodeAs: rest.GetSnapshotResponse{},
			want:     snapshot,
		},
		contract.DeleteSnapshot: {
			call: func(ctx context.Context) (any, error) { return nil, c.DeleteSnapshot(ctx, contract.SnapshotID) },
		},
		contract.ListSnapshots: {
			call: func(ctx context.Context) (any, error) {
				return c.ListSnapshots(ctx, 2, "", contract.VolumeID, "")
			},
			decodeAs: rest.ListSnapshotsResponse{},
			want: &rest.ListSnapshotsResponse{
				Snapshots: []*rest.GetSnapshotResponse{
					snapshot,
					{
						ID:             "c56a4180-65aa-42ec-a945-5fd21dec0538",
						Name:           "snap-2",
						SourceVolumeID: contract.VolumeID,
						Size:           contract.ExpandedSize,
						CreationTime:   time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
						ReadyToUse:     true,
					},
				},
				NextToken: "2",
			},
		},
		contract.RestoreSnapshot: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateVolume(ctx, contract.VolumeName, contract.VolumeSize, rest.VolumeOptions{}, rest.VolumeSource{SnapshotID: contract.SnapshotID})
			},
			decodeAs: rest.Error{},
			want:     copying,
		},
		contract.CloneVolume: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateVolume(ctx, contract.VolumeName, contract.VolumeSize, rest.VolumeOptions{}, rest.VolumeSource{VolumeID: contract.VolumeID})
			},
			decodeAs: rest.Error{},
			want:     copying,
		},
		contract.CreateFixed: {
			call: func(ctx context.Context) (any, error) {
				return c.CreateVolume(ctx, contract.VolumeName, contract.VolumeSize, rest.VolumeOptions{Fixed: true, LogicalSectorSize: 4096}, rest.VolumeSource{})
			},
			decodeAs: rest.Error{},
			want:     copying,
		},
	}

	s.Require().Len(calls, len(contract.Cases), "every contract case needs its client call here")

	for _, tc := range contract.Cases {
		s.Run(tc.Name, func() {
			call, found := calls[tc.Name]
			s.Require().True(found, "no client call for case %q", tc.Name)

			if body := tc.Body(); body != nil {
				// Every field the service sends must be one the client decodes.
				decoder := json.NewDecoder(bytes.NewReader(body))
				decoder.DisallowUnknownFields()
				target := reflect.New(reflect.TypeOf(call.decodeAs)).Interface()
				s.Require().NoError(decoder.Decode(target), "fixture %s has a field the client does not decode", tc.Fixture)
			}

			cs.expect(tc)
			got, err := call.call(s.T().Context())
			s.Require().Empty(cs.lastMismatch())

			if tc.Status >= http.StatusBadRequest {
				s.Require().Equal(call.want, err)
				return
			}

			s.Require().NoError(err)

			if call.want != nil {
				s.Require().Equal(call.want, got)
			}
		})
	}
}
