//go:build windows

package controller

import (
	"os"

	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
)

func (s *ControllerTestSuite) TestUnpublishVolume() {

	var (
		volId  = uuid.NewString()
		nodeId = uuid.NewString()
		path   = "C:\\Temp\\test.vhdx"
	)

	getDiskResponse := &models.GetVHDResponse{
		Path:           path,
		DiskIdentifier: volId,
		Name:           "pv1",
		Size:           10 * constants.MiB,
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(getDiskResponse), "", nil).Once()
	s.shell.EXPECT().Execute(mock.Anything).Return("", "", nil).Once()

	err := s.server.UnpublishVolume(volId, nodeId)

	s.Require().NoError(err)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_UNPUBLISHED))
}

// CSI requires ControllerUnpublishVolume to succeed when the volume is gone.
func (s *ControllerTestSuite) TestUnpublishVolumeSucceedsIfDiskDoesNotExist() {

	var (
		volId  = uuid.NewString()
		nodeId = uuid.NewString()
	)

	// Get-PVDisk fails with NOT_FOUND; Dismount-PVDisk is never called.
	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()

	err := s.server.UnpublishVolume(volId, nodeId)

	s.Require().NoError(err)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_UNPUBLISHED))
}

func (s *ControllerTestSuite) TestUnpublishVolumeFailsOnOtherErrors() {

	var (
		volId  = uuid.NewString()
		nodeId = uuid.NewString()
	)

	s.shell.EXPECT().Execute(mock.Anything).Return("", "INTERNAL : boom", os.ErrInvalid).Once()

	err := s.server.UnpublishVolume(volId, nodeId)

	s.Require().Error(err)
	restErr := &rest.Error{}
	s.Require().ErrorAs(err, &restErr)
	s.Require().Equal(codes.Internal, restErr.Code)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_UNPUBLISH_VOLUME_FAILED))
}
