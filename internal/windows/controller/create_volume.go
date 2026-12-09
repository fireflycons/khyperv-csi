//go:build windows

// NOTES:
//
// Volume name will be the filename of the VHD file created in the PV storage directory

package controller

import (
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/common"
	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

func (s *controllerServer) CreateVolume(name string, size int64, options rest.VolumeOptions, source rest.VolumeSource) (*rest.GetVolumeResponse, error) {

	log := s.log.WithFields(logrus.Fields{
		"volume_name":    name,
		"storage_size":   common.FormatBytes(size),
		"volume_options": options,
		"volume_source":  source,
		"method":         "create_volume",
	})
	log.Debug(messages.CONTROLLER_CREATE_VOLUME)

	// Copies and fixed disks are made in the background
	background := source.IsSet() || options.Fixed

	if background {
		s.copyMu.Lock()
		defer s.copyMu.Unlock()

		// A job that is running, or failed, is the answer. A finished one
		// is found by name below.
		if err := s.volumeCopyStatus(name, log); err != nil {
			return nil, err
		}
	}

	vol, err := vhd.GetByName(s.runner, s.PVStore, name)

	if err != nil {
		restErr := s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED, codes.NotFound)

		// We generally expect the disk to not be found
		if restErr.Code != codes.NotFound {
			return nil, restErr
		}
	}

	if vol != nil {

		if vol.Size != size {
			log.Error(messages.CONTROLLER_VOLUME_EXISTS)
			return nil, rest.NewError(codes.AlreadyExists, fmt.Sprintf("invalid option requested size: %d", size))
		}

		if !optionsMatch(vol, options) {
			log.Error(messages.CONTROLLER_VOLUME_EXISTS)
			return nil, rest.NewError(codes.AlreadyExists, fmt.Sprintf("volume exists with different options: %+v", options))
		}

		log.Debug(messages.CONTROLLER_VOLUME_ALREADY_CREATED)

		return &rest.GetVolumeResponse{
			Name: vol.Name,
			ID:   vol.DiskIdentifier,
			Size: vol.Size,
		}, nil
	}

	if source.IsSet() {
		return nil, s.startVolumeCopy(name, size, source, log)
	}

	if options.Fixed {
		return nil, s.startFixedVolume(name, size, options, log)
	}

	vol, err = vhd.New(
		s.runner,
		name,
		s.PVStore,
		size,
		options,
	)

	if err != nil {
		log.Error(err.Error())
		restErr := &rest.Error{}

		if errors.As(err, &restErr) && restErr.Code == codes.ResourceExhausted {
			log.Error(messages.CONTROLLER_STORAGE_FULL)
			return nil, restErr
		}

		return nil, rest.NewError(codes.Internal, err.Error())
	}

	resp := &rest.GetVolumeResponse{
		Name: vol.Name,
		ID:   vol.DiskIdentifier,
		Size: vol.Size,
	}

	log.WithField("response", resp).Info(messages.CONTROLLER_VOLUME_CREATED)

	return resp, nil
}

// optionsMatch reports whether the disk has every option that is set.
// An option that is not set matches any value.
func optionsMatch(vol *models.GetVHDResponse, options rest.VolumeOptions) bool {

	matches := func(want, have int64) bool {
		return want == 0 || want == have
	}

	if options.Fixed && vol.VhdType != models.VhdTypeFixed {
		return false
	}

	return matches(options.BlockSize, vol.BlockSize) &&
		matches(options.LogicalSectorSize, vol.LogicalSectorSize) &&
		matches(options.PhysicalSectorSize, vol.PhysicalSectorSize)
}
