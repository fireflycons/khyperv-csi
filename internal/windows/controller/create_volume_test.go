//go:build windows

package controller

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
)

func (s *ControllerTestSuite) TestCreate() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	newVhdResponse := &models.GetVHDResponse{
		Path:           fmt.Sprintf("C:\\Temp\\pv1;%s.vhdx", constants.ZeroUUID),
		Name:           "pv1",
		Size:           size,
		DiskIdentifier: diskId,
	}

	expected := &rest.GetVolumeResponse{
		ID:   diskId,
		Size: size,
		Name: "pv1",
	}

	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()
	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(newVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(expected, actual)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_CREATED))
}

func (s *ControllerTestSuite) TestCreateUnderMinSize() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	newVhdResponse := &models.GetVHDResponse{
		Path:           fmt.Sprintf("C:\\Temp\\pv1;%s.vhdx", constants.ZeroUUID),
		Name:           "pv1",
		Size:           constants.MinimumVolumeSizeInBytes,
		DiskIdentifier: diskId,
	}

	expected := &rest.GetVolumeResponse{
		ID:   diskId,
		Size: constants.MinimumVolumeSizeInBytes,
		Name: "pv1",
	}

	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()
	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(newVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(expected, actual)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_CREATED))
}

func (s *ControllerTestSuite) TestCreateIdempotent() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	existingVhdResponse := &models.GetVHDResponse{
		Path:           fmt.Sprintf("C:\\Temp\\pv1;%s.vhdx", constants.ZeroUUID),
		Name:           "pv1",
		Size:           size,
		DiskIdentifier: diskId,
	}

	expected := &rest.GetVolumeResponse{
		ID:   diskId,
		Size: size,
		Name: "pv1",
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(existingVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(expected, actual)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_ALREADY_CREATED))
}

func (s *ControllerTestSuite) TestCreateResourceExhausted() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()
	s.shell.EXPECT().Execute(mock.Anything).Return("", "RESOURCE_EXHAUSTED : Insufficient storage", errors.New("exit status 1")).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})
	s.Require().Nil(actual)

	targetErr := &rest.Error{}
	s.Require().ErrorAs(err, &targetErr)
	s.Require().Equal(codes.ResourceExhausted, targetErr.Code)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_STORAGE_FULL))
}

func (s *ControllerTestSuite) TestCreateWithDifferentSizeWhenDiskExistsIsError() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	exitingVhdResponse := &models.GetVHDResponse{
		Path:           fmt.Sprintf("C:\\Temp\\pv1;%s.vhdx", constants.ZeroUUID),
		Name:           "pv1",
		Size:           size * 2,
		DiskIdentifier: diskId,
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(exitingVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})
	s.Require().Nil(actual)

	targetErr := &rest.Error{}
	s.Require().ErrorAs(err, &targetErr)
	s.Require().Equal(codes.AlreadyExists, targetErr.Code)
}

func (s *ControllerTestSuite) TestCreateWithOptions() {

	const (
		size   = 10 * constants.MiB
		diskId = constants.ZeroUUID
	)

	options := rest.VolumeOptions{
		BlockSize:          constants.MiB,
		LogicalSectorSize:  4096,
		PhysicalSectorSize: 4096,
	}

	newVhdResponse := &models.GetVHDResponse{
		Path:               fmt.Sprintf("C:\\Temp\\pv1;%s.vhdx", constants.ZeroUUID),
		Name:               "pv1",
		Size:               size,
		DiskIdentifier:     diskId,
		BlockSize:          options.BlockSize,
		LogicalSectorSize:  options.LogicalSectorSize,
		PhysicalSectorSize: options.PhysicalSectorSize,
	}

	passesOptions := mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "New-PVDisk") &&
			strings.Contains(cmd, "-BlockSizeBytes 1048576") &&
			strings.Contains(cmd, "-LogicalSectorSizeBytes 4096") &&
			strings.Contains(cmd, "-PhysicalSectorSizeBytes 4096")
	})

	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()
	s.shell.EXPECT().Execute(passesOptions).Return(s.JSON(newVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, options, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(diskId, actual.ID)
}

func (s *ControllerTestSuite) TestCreateWithoutOptionsPassesNone() {

	const size = 10 * constants.MiB

	passesNoOptions := mock.MatchedBy(func(cmd string) bool {
		return strings.Contains(cmd, "New-PVDisk") && !strings.Contains(cmd, "SizeBytes")
	})

	s.shell.EXPECT().Execute(mock.Anything).Return("", "NOT_FOUND : ", os.ErrNotExist).Once()
	s.shell.EXPECT().Execute(passesNoOptions).Return(s.JSON(&models.GetVHDResponse{Size: size}), "", nil).Once()

	_, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{}, rest.VolumeSource{})

	s.Require().NoError(err)
}

func (s *ControllerTestSuite) TestCreateIdempotentWithOptions() {

	const size = 10 * constants.MiB

	existingVhdResponse := &models.GetVHDResponse{
		Name:               "pv1",
		Size:               size,
		DiskIdentifier:     constants.ZeroUUID,
		BlockSize:          32 * constants.MiB,
		LogicalSectorSize:  4096,
		PhysicalSectorSize: 4096,
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(existingVhdResponse), "", nil).Once()

	// Only the options that are set are compared
	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{LogicalSectorSize: 4096}, rest.VolumeSource{})

	s.Require().NoError(err)
	s.Require().Equal(constants.ZeroUUID, actual.ID)
	s.Require().True(s.logBuffer.ContainsMessage(messages.CONTROLLER_VOLUME_ALREADY_CREATED))
}

func (s *ControllerTestSuite) TestCreateWithDifferentOptionsWhenDiskExistsIsError() {

	const size = 10 * constants.MiB

	existingVhdResponse := &models.GetVHDResponse{
		Name:               "pv1",
		Size:               size,
		DiskIdentifier:     constants.ZeroUUID,
		BlockSize:          32 * constants.MiB,
		LogicalSectorSize:  512,
		PhysicalSectorSize: 4096,
	}

	s.shell.EXPECT().Execute(mock.Anything).Return(s.JSON(existingVhdResponse), "", nil).Once()

	actual, err := s.server.CreateVolume("pv1", size, rest.VolumeOptions{LogicalSectorSize: 4096}, rest.VolumeSource{})
	s.Require().Nil(actual)

	targetErr := &rest.Error{}
	s.Require().ErrorAs(err, &targetErr)
	s.Require().Equal(codes.AlreadyExists, targetErr.Code)
}
