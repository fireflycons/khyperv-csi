//go:build windows

package controller

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
)

func (s *ControllerTestSuite) TestListVolumes() {

	vols := &models.ListVHDResponse{
		VHDs:      make([]models.GetVHDResponse, 10),
		NextToken: "10",
	}

	for i := range vols.VHDs {
		vols.VHDs[i].DiskIdentifier = fmt.Sprintf("disk-%d", i)
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(vols), "", nil).Once()

	resp, err := s.server.ListVolumes(0, "")

	s.Require().NoError(err)
	s.Require().Len(resp.Volumes, len(vols.VHDs))
	s.Require().Equal("10", resp.NextToken)

	for i, v := range resp.Volumes {
		s.Require().Equal(vols.VHDs[i].DiskIdentifier, v.DiskIdentifier)
	}

	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUMES_LISTED))
}

// TestListVolumesContract checks the JSON the server sends against the field
// names the in-cluster client decodes (rest.ListVolumesResponse). The client's
// tests mock HTTP with the client's own types, so they cannot catch a mismatch.
func (s *ControllerTestSuite) TestListVolumesContract() {

	s.Run("with volumes", func() {
		vols := &models.ListVHDResponse{
			VHDs: []models.GetVHDResponse{
				{Path: `C:\pv\pvc-1.vhdx`, Name: "pvc-1", Size: 1024, DiskIdentifier: "0F8FAD5B-D9CB-469F-A165-70867728950E"},
			},
			NextToken: "1",
		}

		s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(vols), "", nil).Once()

		resp, err := s.server.ListVolumes(1, "")
		s.Require().NoError(err)

		var body map[string]any
		s.Require().NoError(json.Unmarshal([]byte(s.JSON(resp)), &body))

		s.Require().ElementsMatch([]string{"volumes", "next_token"}, slices.Collect(maps.Keys(body)))
		s.Require().Equal("1", body["next_token"])

		volumes, ok := body["volumes"].([]any)
		s.Require().True(ok, "volumes must be a JSON array")
		s.Require().Len(volumes, 1)

		volume, ok := volumes[0].(map[string]any)
		s.Require().True(ok)
		s.Require().Equal("0F8FAD5B-D9CB-469F-A165-70867728950E", volume["DiskIdentifier"])
		s.Require().Equal("pvc-1", volume["Name"])
		s.Require().InDelta(1024, volume["Size"], 0)
	})

	s.Run("empty store", func() {
		// Get-PVDisks returns {} for an empty store.
		s.shell.EXPECT().Execute(mock.Anything).Return("{}", "", nil).Once()

		resp, err := s.server.ListVolumes(0, "")
		s.Require().NoError(err)

		s.Require().JSONEq(`{"volumes":[]}`, s.JSON(resp))
	})
}

func (s *ControllerTestSuite) TestListVolumesInvalidPath() {

	s.shell.EXPECT().Execute(mock.Anything).Return("", "INVALID_ARGUMENT :", os.ErrInvalid).Once()

	_, err := s.server.ListVolumes(0, "")

	s.Require().Error(err)

	restErr := &rest.Error{}
	s.Require().ErrorAs(err, &restErr)
	s.Require().Equal(codes.InvalidArgument, restErr.Code)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_LIST_VOLUMES_FAILED))
}
