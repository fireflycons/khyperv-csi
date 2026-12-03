package hyperv

import (
	"bytes"
	"context"
	"net/http"

	"github.com/stretchr/testify/mock"
)

// Response bodies exactly as the Windows service sends them, written out by
// hand so that a change to either side shows up as a failure.
const (
	listVmsServerJSON = `{"VMs":[` +
		`{"Name":"node-1","Id":"7c9e6679-7425-40de-944b-e07fc1f90ae7","Path":"C:\\VMs\\node-1","Generation":2},` +
		`{"Name":"node-2","Id":"3f2504e0-4f89-11d3-9a0c-0305e82c3301","Path":"C:\\VMs\\node-2","Generation":1}` +
		`]}`

	getVmServerJSON = `{"Name":"node-1","Id":"7c9e6679-7425-40de-944b-e07fc1f90ae7","Path":"C:\\VMs\\node-1","Generation":2}`
)

func (s *ClientTestSuite) TestListVms() {

	s.mockHttp.EXPECT().Do(mock.MatchedBy(func(req *http.Request) bool {
		return req.Method == http.MethodGet && req.URL.Path == "/vms" && req.URL.RawQuery == ""
	})).Return(
		&http.Response{
			StatusCode: http.StatusOK,
			Body:       &closeableBuffer{buf: bytes.NewBufferString(listVmsServerJSON)},
		},
		nil,
	)

	actual, err := s.client.ListVms(context.Background())

	s.Require().NoError(err)
	s.Require().Len(actual.VMs, 2)
	s.Require().Equal("node-1", actual.VMs[0].Name)
	s.Require().Equal("7c9e6679-7425-40de-944b-e07fc1f90ae7", actual.VMs[0].ID)
	s.Require().Equal(`C:\VMs\node-1`, actual.VMs[0].Path)
	s.Require().Equal(2, actual.VMs[0].Generation)
	s.Require().Equal("node-2", actual.VMs[1].Name)
}

func (s *ClientTestSuite) TestGetVm() {

	const nodeId = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

	s.mockHttp.EXPECT().Do(mock.MatchedBy(func(req *http.Request) bool {
		return req.Method == http.MethodGet && req.URL.Path == "/vm" && req.URL.Query().Get("id") == nodeId
	})).Return(
		&http.Response{
			StatusCode: http.StatusOK,
			Body:       &closeableBuffer{buf: bytes.NewBufferString(getVmServerJSON)},
		},
		nil,
	)

	actual, err := s.client.GetVm(context.Background(), nodeId)

	s.Require().NoError(err)
	s.Require().Equal("node-1", actual.Name)
	s.Require().Equal(nodeId, actual.ID)
	s.Require().Equal(`C:\VMs\node-1`, actual.Path)
	s.Require().Equal(2, actual.Generation)
}
