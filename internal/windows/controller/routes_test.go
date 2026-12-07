//go:build windows

package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// newRouteTestRouter registers the handlers on the service's routes. Unless a
// test sets Execute expectations on the mock shell, a request that reaches
// PowerShell fails the test.
func (s *ControllerTestSuite) newRouteTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	RegisterRoutes(router, s.server)

	return router
}

func (s *ControllerTestSuite) TestInvalidIdentifiersAreRejected() {

	const validID = "0f8fad5b-d9cb-469f-a165-70867728950e"

	// Values that must never reach PowerShell. Each is escaped into the URL below.
	badIDs := []string{
		"*",
		"$(calc)",
		"x'; calc; '",
		"pvc-1",
		validID + "*",
		"0f8fad5b-d9cb-469f-a165-70867728950",
	}

	badNames := []string{
		"*",
		"pvc-*",
		"$(calc)",
		"x'; calc; '",
		"a;b",
		"a b",
		"[p]vc",
		"pvc’",
	}

	type request struct {
		method string
		path   string
	}

	var requests []request

	for _, id := range badIDs {
		e := url.PathEscape(id)
		requests = append(requests,
			request{http.MethodDelete, "/volume/" + e},
			request{http.MethodPut, "/volume/" + e + "/size/1024"},
			request{http.MethodPut, "/attachment/" + e + "/volume/" + validID},
			request{http.MethodPut, "/attachment/" + validID + "/volume/" + e},
			request{http.MethodDelete, "/attachment/" + e + "/volume/" + validID},
			request{http.MethodDelete, "/attachment/" + validID + "/volume/" + e},
			request{http.MethodGet, "/vm?id=" + url.QueryEscape(id)},
			request{http.MethodDelete, "/snapshot/" + e},
			request{http.MethodPost, "/snapshot/snap-1/volume/" + e},
			request{http.MethodGet, "/snapshots?sourcevolumeid=" + url.QueryEscape(id)},
			request{http.MethodGet, "/snapshots?snapshotid=" + url.QueryEscape(id)},
			request{http.MethodPost, "/volume/pvc-1/size/1024?sourceSnapshotId=" + url.QueryEscape(id)},
			request{http.MethodPost, "/volume/pvc-1/size/1024?sourceVolumeId=" + url.QueryEscape(id)},
		)
	}

	for _, name := range badNames {
		e := url.PathEscape(name)
		requests = append(requests,
			request{http.MethodGet, "/volume/" + e},
			request{http.MethodPost, "/volume/" + e + "/size/1024"},
			request{http.MethodPost, "/snapshot/" + e + "/volume/" + validID},
		)
	}

	requests = append(requests,
		request{http.MethodGet, "/vm"},
		request{http.MethodGet, "/snapshots?maxentries=x"},
		request{http.MethodGet, "/snapshots?maxentries=-1"},
		// One source, without options
		request{http.MethodPost, "/volume/pvc-1/size/1024?sourceSnapshotId=" + validID + "&sourceVolumeId=" + validID},
		request{http.MethodPost, "/volume/pvc-1/size/1024?sourceSnapshotId=" + validID + "&blockSize=1048576"},
	)

	router := s.newRouteTestRouter()

	for _, r := range requests {
		s.Run(r.method+" "+r.path, func() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(s.T().Context(), r.method, r.path, http.NoBody))

			s.Require().Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

			var body rest.Error
			s.Require().NoError(json.NewDecoder(strings.NewReader(rec.Body.String())).Decode(&body))
			s.Require().Equal(codes.InvalidArgument, body.Code)
		})
	}
}

func (s *ControllerTestSuite) TestValidIdentifiersAreAccepted() {

	const (
		volID  = "0F8FAD5B-D9CB-469F-A165-70867728950E"
		nodeID = "{7c9e6679-7425-40de-944b-e07fc1f90ae7}"
	)

	router := s.newRouteTestRouter()

	for _, r := range []struct {
		method string
		path   string
		calls  int // PowerShell calls the handler makes
	}{
		{http.MethodDelete, "/volume/" + volID, 1},
		// Attach and detach look up the disk first.
		{http.MethodPut, "/attachment/" + url.PathEscape(nodeID) + "/volume/" + volID, 2},
		{http.MethodDelete, "/attachment/" + url.PathEscape(nodeID) + "/volume/" + volID, 2},
	} {
		s.Run(r.method+" "+r.path, func() {
			s.shell.EXPECT().Execute(mock.Anything).Return("", "", nil).Times(r.calls)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(s.T().Context(), r.method, r.path, http.NoBody))

			s.Require().Equal(http.StatusNoContent, rec.Code, rec.Body.String())
		})
	}
}

func (s *ControllerTestSuite) TestExpandVolumeReturnsOK() {

	const volID = "0F8FAD5B-D9CB-469F-A165-70867728950E"

	disk := models.GetVHDResponse{Name: "pv1", DiskIdentifier: volID, Size: 5 * constants.MiB}
	resized := disk
	resized.Size = 10 * constants.MiB

	// Disk is looked up, then resized
	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(disk), "", nil).Once()
	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(resized), "", nil).Once()

	rec := httptest.NewRecorder()
	s.newRouteTestRouter().ServeHTTP(rec, httptest.NewRequestWithContext(s.T().Context(), http.MethodPut, "/volume/"+volID+"/size/"+strconv.Itoa(10*constants.MiB), http.NoBody))

	s.Require().Equal(http.StatusOK, rec.Code, rec.Body.String())

	var body rest.ExpandVolumeResponse
	s.Require().NoError(json.NewDecoder(rec.Body).Decode(&body))
	s.Require().Equal(int64(10*constants.MiB), body.CapacityBytes)
	s.Require().True(body.NodeExpansionRequired)
}
