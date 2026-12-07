// Package hyperv implements the client to
// the rest service running on the Hyper-V server
package hyperv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/common"
	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

const (
	maxOperationWaitTime = 30 * time.Second
)

type Client interface {

	// CreateVolume creates a new VHD with the given name, size and options, or
	// a copy of the source if it is set. A copy is made in the background: the
	// call returns code ABORTED until it is done.
	CreateVolume(ctx context.Context, name string, sizeBytes int64, options rest.VolumeOptions, source rest.VolumeSource) (*rest.GetVolumeResponse, error)

	// DeleteVolume deletes a VHD with the given ID
	DeleteVolume(ctx context.Context, volumeId string) error

	// GetVolume retrieves a VHD with the given ID
	GetVolume(ctx context.Context, volumeId string) (*rest.GetVolumeResponse, error)

	// ListVolumes returns a list of provisioned VHDs
	ListVolumes(ctx context.Context, maxEntries int, nextToken string) (*rest.ListVolumesResponse, error)

	// GetCapacity returns the free space remaining for provisioning new VHDs
	GetCapacity(ctx context.Context) (*rest.GetCapacityResponse, error)

	// PublishVolume mounts a volume to a node
	PublishVolume(ctx context.Context, volumeId, nodeId string) error

	// UnpublishVolume dismounts a volume from a node
	UnpublishVolume(ctx context.Context, volumeId, nodeId string) error

	// ExpandVolume enlarges a volume to the given size
	ExpandVolume(ctx context.Context, volumeId string, size int64) (*rest.ExpandVolumeResponse, error)

	// ListVms returns a list of all VMs defined in the Hyper-V server
	ListVms(ctx context.Context) (*rest.ListVMResponse, error)

	// GetVm gets the VM with the given ID
	GetVm(ctx context.Context, nodeId string) (*rest.GetVMResponse, error)

	// HealthCheck performs a health check on the Hyper-V REST service
	HealthCheck(ctx context.Context) (*rest.HealthyResponse, error)

	// CreateSnapshot starts a snapshot of a volume, or reports on the one with
	// that name. ReadyToUse is false until its copy is done.
	CreateSnapshot(ctx context.Context, name, sourceVolumeId string) (*rest.GetSnapshotResponse, error)

	// DeleteSnapshot deletes a snapshot, stopping its copy if it is running
	DeleteSnapshot(ctx context.Context, snapshotId string) error

	// ListSnapshots returns a page of snapshots, only those of the source
	// volume or with the snapshot ID if either is set
	ListSnapshots(ctx context.Context, maxEntries int, nextToken, sourceVolumeId, snapshotId string) (*rest.ListSnapshotsResponse, error)
}

type noResult struct{}

type client struct {
	httpClient httpClient
	addr       *url.URL
	apiKey     string
	logger     *logrus.Entry
}

var _ Client = (*client)(nil)

func NewClient(baseURL string, httpClient httpClient, apiKey string, logger *logrus.Entry) (*client, error) {

	parsedURL, err := url.Parse(baseURL)

	if err != nil {
		return nil, fmt.Errorf("new hyperv client: cannot parse base URL: %w", err)
	}

	return &client{
		httpClient: httpClient,
		addr:       parsedURL,
		apiKey:     apiKey,
		logger:     logger,
	}, nil
}

var errNegativeValue = errors.New("argument value cannot be negative")

// CreateVolume creates a new VHD with the given name, size and options, or a
// copy of the source if it is set.
func (c client) CreateVolume(ctx context.Context, name string, sizeBytes int64, options rest.VolumeOptions, source rest.VolumeSource) (*rest.GetVolumeResponse, error) {

	if sizeBytes < 0 {
		return nil, errNegativeValue
	}

	target := c.addr.ResolveReference(&url.URL{
		Path:     "volume/" + name + "/size/" + strconv.FormatInt(sizeBytes, 10),
		RawQuery: rest.CreateVolumeQuery(options, source).Encode(),
	})

	return apiCall[*rest.GetVolumeResponse](ctx, c, "create volume", target, "POST")
}

// DeleteVolume deletes a VHD with the given ID
func (c client) DeleteVolume(ctx context.Context, volumeId string) error {

	target := c.addr.ResolveReference(&url.URL{
		Path: "volume/" + volumeId,
	})

	_, err := apiCall[*noResult](ctx, c, "delete volume", target, "DELETE")
	return err
}

func (c client) GetVolume(ctx context.Context, volumeId string) (*rest.GetVolumeResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "volume/" + volumeId,
	})

	return apiCall[*rest.GetVolumeResponse](ctx, c, "get volume", target, "GET")
}

// ListVolumes returns a list of provisioned VHDs
func (c client) ListVolumes(ctx context.Context, maxEntries int, nextToken string) (*rest.ListVolumesResponse, error) {

	if maxEntries < 0 {
		return nil, errNegativeValue
	}

	target := c.addr.ResolveReference(&url.URL{
		Path: "volumes",
		RawQuery: url.Values{
			"maxentries": {strconv.FormatInt(int64(maxEntries), 10)},
			"nexttoken":  {nextToken},
		}.Encode(),
	})

	return apiCall[*rest.ListVolumesResponse](ctx, c, "list volumes", target, "GET")
}

// GetCapacity returns the free space remaining for provisioning new VHDs
func (c client) GetCapacity(ctx context.Context) (*rest.GetCapacityResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "capacity",
	})

	return apiCall[*rest.GetCapacityResponse](ctx, c, "get capacity", target, "GET")
}

// ListVms returns a list of all VMs defined in the Hyper-V server
func (c client) ListVms(ctx context.Context) (*rest.ListVMResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "vms",
	})

	return apiCall[*rest.ListVMResponse](ctx, c, "list vms", target, "GET")
}

// GetVm gets the VM with the given ID
func (c client) GetVm(ctx context.Context, nodeId string) (*rest.GetVMResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "vm",
		RawQuery: url.Values{
			"id": {nodeId},
		}.Encode(),
	})

	return apiCall[*rest.GetVMResponse](ctx, c, "get vm", target, "GET")

}

// CreateSnapshot starts a snapshot of a volume, or reports on the one with that name
func (c client) CreateSnapshot(ctx context.Context, name, sourceVolumeId string) (*rest.GetSnapshotResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "snapshot/" + name + "/volume/" + sourceVolumeId,
	})

	return apiCall[*rest.GetSnapshotResponse](ctx, c, "create snapshot", target, "POST")
}

// DeleteSnapshot deletes a snapshot
func (c client) DeleteSnapshot(ctx context.Context, snapshotId string) error {

	target := c.addr.ResolveReference(&url.URL{
		Path: "snapshot/" + snapshotId,
	})

	_, err := apiCall[*noResult](ctx, c, "delete snapshot", target, "DELETE")
	return err
}

// ListSnapshots returns a page of snapshots
func (c client) ListSnapshots(ctx context.Context, maxEntries int, nextToken, sourceVolumeId, snapshotId string) (*rest.ListSnapshotsResponse, error) {

	if maxEntries < 0 {
		return nil, errNegativeValue
	}

	target := c.addr.ResolveReference(&url.URL{
		Path: "snapshots",
		RawQuery: url.Values{
			"maxentries":     {strconv.FormatInt(int64(maxEntries), 10)},
			"nexttoken":      {nextToken},
			"sourcevolumeid": {sourceVolumeId},
			"snapshotid":     {snapshotId},
		}.Encode(),
	})

	return apiCall[*rest.ListSnapshotsResponse](ctx, c, "list snapshots", target, "GET")
}

type publishOp int

const (
	publish publishOp = iota
	unpublish
)

// PublishVolume mounts a volume to a node
func (c client) PublishVolume(ctx context.Context, volumeId, nodeId string) error {

	return c.publisher(ctx, volumeId, nodeId, publish)
}

// UnpublishVolume dismounts a volume from a node
func (c client) UnpublishVolume(ctx context.Context, volumeId, nodeId string) error {

	return c.publisher(ctx, volumeId, nodeId, unpublish)
}

// ExpandVolume expands a volume to the given new size
func (c client) ExpandVolume(ctx context.Context, volumeId string, sizeBytes int64) (*rest.ExpandVolumeResponse, error) {

	if sizeBytes < 0 {
		return nil, errNegativeValue
	}

	target := c.addr.ResolveReference(&url.URL{
		Path: "volume/" + volumeId + "/size/" + strconv.FormatInt(sizeBytes, 10),
	})

	return apiCall[*rest.ExpandVolumeResponse](ctx, c, "expand volume", target, "PUT")
}

// HealthCheck performs a basic check on the backend REST service
func (c client) HealthCheck(ctx context.Context) (*rest.HealthyResponse, error) {

	target := c.addr.ResolveReference(&url.URL{
		Path: "healthz",
	})

	return apiCall[*rest.HealthyResponse](ctx, c, "health check", target, "GET")
}

func (c client) publisher(ctx context.Context, volumeId, nodeId string, op publishOp) error {

	method, opName := func() (string, string) {
		if op == publish {
			return "PUT", "publish"
		}
		return "DELETE", "unpublish"
	}()

	target := c.addr.ResolveReference(&url.URL{
		Path: "attachment/" + nodeId + "/volume/" + volumeId,
	})

	_, err := apiCall[*noResult](ctx, c, opName+" volume", target, method)
	return err
}

// apiCall prepares and executes an API call to the Hyper-V REST service.
// It handles timeouts, request creation, and response parsing.
func apiCall[T *Q, Q any](ctx context.Context, c client, operation string, target *url.URL, method string) (T, error) {

	var requestCtx = ctx

	if ctx == context.Background() || ctx == context.TODO() {
		var cancel context.CancelFunc
		requestCtx, cancel = context.WithTimeout(ctx, maxOperationWaitTime)
		defer cancel()
	}

	request, err := http.NewRequestWithContext(requestCtx, method, target.String(), http.NoBody)

	if err != nil {
		return nil, fmt.Errorf("%s: cannot create request: %w", operation, err)
	}

	request.Header.Set(constants.ApiKeyHeader, c.apiKey)

	if c.logger != nil {
		c.logger.WithFields(logrus.Fields{
			"curl":      requestToCurl(request),
			"operation": operation,
		}).Debug("")
	}

	httpResponse, err := c.httpClient.Do(request)

	if err != nil {
		return nil, fmt.Errorf("%s: error making request: %w", operation, err)
	}

	var bodyData []byte

	if httpResponse.Body != nil {

		bodyData, err = io.ReadAll(httpResponse.Body)
		_ = httpResponse.Body.Close()

		if err != nil {
			return nil, fmt.Errorf("%s: error reading result: %w", operation, err)
		}
	}

	if httpResponse.StatusCode >= http.StatusBadRequest {
		return nil, errorFromResponse(operation, httpResponse.StatusCode, bodyData)
	}

	var q Q
	apiResponse := &q

	if len(bodyData) > 0 {
		// A response is expected
		if err := json.Unmarshal(bodyData, apiResponse); err != nil {
			return nil, fmt.Errorf("%s: error unmarshaling response data: %w", operation, err)
		}
	}

	return apiResponse, nil
}

// maxErrorBodyInMessage is how much of a non-JSON error body is quoted in the error message.
const maxErrorBodyInMessage = 256

// statusToCode maps the HTTP status of an error response that does not carry a
// rest.Error body to a gRPC code. It is the reverse of the server's codeLookup.
//
// 404 is deliberately absent: the service always sends a rest.Error body with its
// own NotFound errors, so a bare 404 means the route does not exist (for example a
// client/server version mismatch). Reporting that as NotFound would let the CO treat
// a volume as deleted or detached when it is not.
var statusToCode = map[int]codes.Code{
	http.StatusBadRequest:         codes.InvalidArgument,
	http.StatusUnauthorized:       codes.Unauthenticated,
	http.StatusForbidden:          codes.PermissionDenied,
	http.StatusConflict:           codes.AlreadyExists,
	http.StatusPreconditionFailed: codes.FailedPrecondition,
	http.StatusNotImplemented:     codes.Unimplemented,
	http.StatusServiceUnavailable: codes.Unavailable,
	http.StatusGatewayTimeout:     codes.DeadlineExceeded,
}

// errorFromResponse builds the error for an HTTP error response. The service sends a
// rest.Error body; anything else (a proxy or router error page, an empty body, or a body
// whose code is OK) is mapped from the HTTP status, so it is never mistaken for success.
func errorFromResponse(operation string, statusCode int, body []byte) *rest.Error {

	errorObj := &rest.Error{}

	if err := json.Unmarshal(body, errorObj); err == nil && errorObj.Code != codes.OK {
		return errorObj
	}

	code, ok := statusToCode[statusCode]
	if !ok {
		code = codes.Internal
	}

	detail := errorObj.Message
	if detail == "" {
		detail = strings.TrimSpace(string(body))
		if len(detail) > maxErrorBodyInMessage {
			detail = detail[:maxErrorBodyInMessage] + "..."
		}
	}

	message := fmt.Sprintf("%s: HTTP %d %s", operation, statusCode, http.StatusText(statusCode))
	if detail != "" {
		message += ": " + detail
	}

	return rest.NewError(code, message)
}

func requestToCurl(req *http.Request) string {

	if req == nil {
		return ""
	}

	apiKey := req.Header.Get(constants.ApiKeyHeader)

	return fmt.Sprintf(
		"curl -X %s -H '%s: %s' %s",
		func() string {
			if strings.TrimSpace(req.Method) == "" {
				return "GET"
			}
			return strings.ToUpper(req.Method)
		}(),
		constants.ApiKeyHeader,
		common.Redact(apiKey),
		req.URL.String(),
	)
}
