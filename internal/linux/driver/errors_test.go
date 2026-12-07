//go:build linux

package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/fireflycons/hypervcsi/internal/hyperv"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

func (s *driverTestSuite) TestProcessErrorReturnCodes() {

	logger := logrus.New()
	logger.Out = io.Discard
	log := logger.WithField("test", true)

	for name, tc := range map[string]struct {
		err  error
		code codes.Code
	}{
		"service error": {rest.NewError(codes.NotFound, "no such disk"), codes.NotFound},
		"service unreachable": {
			fmt.Errorf("create volume: error making request: %w", &url.Error{Op: "Post", URL: "https://host", Err: errors.New("connection refused")}),
			codes.Unavailable,
		},
		"timeout": {
			fmt.Errorf("create volume: error making request: %w", &url.Error{Op: "Post", URL: "https://host", Err: context.DeadlineExceeded}),
			codes.DeadlineExceeded,
		},
		"other": {errors.New("create volume: error unmarshaling response data"), codes.Internal},
	} {
		s.Run(name, func() {
			s.Require().Equal(tc.code, status.Code(processErrorReturn(tc.err, log, "create volume")))
		})
	}
}

// TestServiceDownIsUnavailable checks the error the real client returns when
// the service is down. external-provisioner treats Unavailable as not final,
// and calls again even after the PVC is deleted, so a volume that a
// background copy finishes is deleted rather than left behind.
func (s *driverTestSuite) TestServiceDownIsUnavailable() {

	server := httptest.NewServer(nil)
	addr := server.URL + "/"
	server.Close()

	client, err := hyperv.NewClient(addr, server.Client(), "key", nil)
	s.Require().NoError(err)

	d, _ := newControllerTestDriver()
	d.hypervClient = client

	_, err = d.CreateVolume(context.Background(), copyRequest(nil))

	s.Require().Equal(codes.Unavailable, status.Code(err), err)
}
