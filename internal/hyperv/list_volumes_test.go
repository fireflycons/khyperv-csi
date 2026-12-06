package hyperv

import (
	"bytes"
	"context"
	"net/http"

	"github.com/stretchr/testify/mock"
)

// listVolumesServerJSON is a /volumes response body exactly as the Windows
// service sends it. It is written out by hand, not generated from the
// client's own types, so that a change to either side shows up as a failure.
const listVolumesServerJSON = `{
	"volumes": [
		{
			"Path": "C:\\Kubernetes Persistent Volumes\\pvc-1;0F8FAD5B-D9CB-469F-A165-70867728950E.vhdx",
			"Name": "pvc-1",
			"Size": 1073741824,
			"DiskIdentifier": "0F8FAD5B-D9CB-469F-A165-70867728950E",
			"Host": "7C9E6679-7425-40DE-944B-E07FC1F90AE7"
		},
		{
			"Path": "C:\\Kubernetes Persistent Volumes\\pvc-2;3F2504E0-4F89-11D3-9A0C-0305E82C3301.vhdx",
			"Name": "pvc-2",
			"Size": 2147483648,
			"DiskIdentifier": "3F2504E0-4F89-11D3-9A0C-0305E82C3301"
		}
	],
	"next_token": "2"
}`

func (s *ClientTestSuite) TestListVolume() {

	s.mockHttp.EXPECT().Do(mock.MatchedBy(func(req *http.Request) bool {
		return req.Method == http.MethodGet &&
			req.URL.Path == "/volumes" &&
			req.URL.Query().Get("maxentries") == "2" &&
			req.URL.Query().Get("nexttoken") == ""
	})).Return(
		&http.Response{
			StatusCode: http.StatusOK,
			Body: &closeableBuffer{
				buf: bytes.NewBufferString(listVolumesServerJSON),
			},
		},
		nil,
	)

	actual, err := s.client.ListVolumes(context.Background(), 2, "")

	s.Require().NoError(err)
	s.Require().Equal("2", actual.NextToken)
	s.Require().Len(actual.Volumes, 2)

	s.Require().Equal("0F8FAD5B-D9CB-469F-A165-70867728950E", actual.Volumes[0].DiskIdentifier)
	s.Require().Equal("pvc-1", actual.Volumes[0].Name)
	s.Require().Equal(int64(1073741824), actual.Volumes[0].Size)
	s.Require().NotNil(actual.Volumes[0].Host)
	s.Require().Equal("7C9E6679-7425-40DE-944B-E07FC1F90AE7", *actual.Volumes[0].Host)

	s.Require().Equal("3F2504E0-4F89-11D3-9A0C-0305E82C3301", actual.Volumes[1].DiskIdentifier)
	s.Require().Nil(actual.Volumes[1].Host)
}

func (s *ClientTestSuite) TestListVolumesNegativeEntriesIsError() {

	_, err := s.client.ListVolumes(context.Background(), -1, "")
	s.Require().Error(err)
	s.Require().ErrorIs(err, errNegativeValue)
}
