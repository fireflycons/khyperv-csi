package hyperv

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// Test all code paths of the execute method called
// by all Hyper-V client methods

func (s *ClientTestSuite) TestExecute() {

	expected := &rest.GetVolumeResponse{
		ID:   "id",
		Size: 1,
	}

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusCreated,
			Body: &closeableBuffer{
				buf: bytes.NewBuffer(
					s.MustMarshalJSON(expected),
				),
			},
		},
		nil,
	)

	actual, err := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

	s.Require().NoError(err)
	s.Require().Equal(expected, actual)
}

func (s *ClientTestSuite) TestExecuteNoResult() {

	expected := &noResult{}

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusCreated,
			Body: &closeableBuffer{
				buf: &bytes.Buffer{},
			},
		},
		nil,
	)

	actual, err := apiCall[*noResult](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

	s.Require().NoError(err)
	s.Require().Equal(expected, actual)
}

func (s *ClientTestSuite) TestExecuteFailOnDo() {

	underlyingError := errors.New("an error")

	req := s.mustRequestURL()

	expected := &url.Error{
		Op:  "GET",
		URL: req.String(),
		Err: underlyingError,
	}

	s.mockHttp.EXPECT().Do(mock.Anything).Return(nil, expected)

	_, actual := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", req, "GET")
	s.Require().Error(actual)
	s.Require().Contains(actual.Error(), "error making request")
	urlErr := &url.Error{}
	s.Require().ErrorAs(actual, &urlErr)
	s.Require().Equal(expected, urlErr)
}

func (s *ClientTestSuite) TestExecuteFailOnStatus() {

	expected := &rest.Error{
		Code:    codes.Internal,
		Message: "an error",
	}

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusInternalServerError,
			Body: &closeableBuffer{
				buf: bytes.NewBuffer(
					s.MustMarshalJSON(expected),
				),
			},
		},
		nil,
	)

	_, actual := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

	s.Require().Error(actual)
	restErr := &rest.Error{}
	s.Require().ErrorAs(actual, &restErr)
	s.Require().Equal(expected, restErr)
}

func (s *ClientTestSuite) TestExecuteFailUnmarshallingResponse() {

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusCreated,
			Body: &closeableBuffer{
				buf: bytes.NewBuffer([]byte("this cannot be unmarshaled")),
			},
		},
		nil,
	)

	_, err := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

	s.Require().Error(err)
	s.Require().Contains(err.Error(), "error unmarshaling response data")
}

func (s *ClientTestSuite) TestExecuteMapsNonRestErrorsFromStatus() {

	tests := []struct {
		name        string
		status      int
		body        string
		code        codes.Code
		msgContains string
	}{
		{name: "plain text 400", status: http.StatusBadRequest, body: "bad", code: codes.InvalidArgument, msgContains: "HTTP 400 Bad Request: bad"},
		{name: "plain text 401", status: http.StatusUnauthorized, body: "no", code: codes.Unauthenticated},
		{name: "plain text 403", status: http.StatusForbidden, body: "no", code: codes.PermissionDenied},
		{name: "plain text 409", status: http.StatusConflict, code: codes.AlreadyExists},
		{name: "plain text 412", status: http.StatusPreconditionFailed, code: codes.FailedPrecondition},
		{name: "plain text 501", status: http.StatusNotImplemented, code: codes.Unimplemented},
		{name: "html 502 from a proxy", status: http.StatusBadGateway, body: "<html>bad gateway</html>", code: codes.Internal, msgContains: "<html>bad gateway</html>"},
		{name: "plain text 503", status: http.StatusServiceUnavailable, code: codes.Unavailable},
		{name: "plain text 504", status: http.StatusGatewayTimeout, code: codes.DeadlineExceeded},
		{name: "unmapped 500", status: http.StatusInternalServerError, body: "this cannot be unmarshaled", code: codes.Internal},
		{name: "router 404 is not NotFound", status: http.StatusNotFound, body: "404 page not found", code: codes.Internal, msgContains: "404 page not found"},
		{name: "empty body", status: http.StatusServiceUnavailable, code: codes.Unavailable, msgContains: "test: HTTP 503 Service Unavailable"},
		{name: "empty JSON object is not OK", status: http.StatusBadRequest, body: "{}", code: codes.InvalidArgument},
		{name: "JSON code OK is not OK", status: http.StatusForbidden, body: `{"code":0,"message":"denied"}`, code: codes.PermissionDenied, msgContains: "denied"},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.mockHttp.EXPECT().Do(mock.Anything).Return(
				&http.Response{
					StatusCode: test.status,
					Body: &closeableBuffer{
						buf: bytes.NewBufferString(test.body),
					},
				},
				nil,
			).Once()

			_, err := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

			s.Require().Error(err)
			restErr := &rest.Error{}
			s.Require().ErrorAs(err, &restErr)
			s.Require().Equal(test.code, restErr.Code)
			s.Require().Contains(restErr.Message, test.msgContains)
		})
	}
}

func (s *ClientTestSuite) TestExecuteTruncatesLongErrorBody() {

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusBadGateway,
			Body: &closeableBuffer{
				buf: bytes.NewBufferString(strings.Repeat("x", 10*maxErrorBodyInMessage)),
			},
		},
		nil,
	)

	_, err := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")

	restErr := &rest.Error{}
	s.Require().ErrorAs(err, &restErr)
	s.Require().Less(len(restErr.Message), 2*maxErrorBodyInMessage)
	s.Require().True(strings.HasSuffix(restErr.Message, "..."))
}

func (s *ClientTestSuite) TestExecuteFailOnTimeout() {

	s.mockHttp.EXPECT().Do(mock.Anything).RunAndReturn(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()

	_, err := apiCall[*rest.GetVolumeResponse](ctx, s.client, "test", s.mustRequestURL(), "GET")
	s.Require().Error(err)
	s.Require().Contains(err.Error(), "error making request: context deadline exceeded")
}

var errRead = errors.New("read error")

type readerWithError struct{}

func (readerWithError) Read([]byte) (int, error) {
	return 0, errRead
}

func (readerWithError) Close() error {
	return nil
}

func (s *ClientTestSuite) TestExecuteFailReadResponseBody() {

	s.mockHttp.EXPECT().Do(mock.Anything).Return(
		&http.Response{
			StatusCode: http.StatusOK,
			Body:       &readerWithError{},
		},
		nil,
	)

	_, err := apiCall[*rest.GetVolumeResponse](context.Background(), s.client, "test", s.mustRequestURL(), "GET")
	s.Require().Error(err)
	s.Require().ErrorIs(err, errRead)
	s.Require().Contains(err.Error(), "error reading result")
}
