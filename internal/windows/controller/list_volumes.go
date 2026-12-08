//go:build windows

package controller

import (
	"github.com/sirupsen/logrus"

	"github.com/fireflycons/hypervcsi/internal/models"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

// ListVolumes returns a page of the volumes in the PV store, in the
// rest.ListVolumesResponse shape the in-cluster client decodes.
func (s *controllerServer) ListVolumes(maxEntries int32, nextToken string) (*rest.ListVolumesResponse, error) {

	log := s.log.WithFields(logrus.Fields{
		"max_entries":        maxEntries,
		"req_starting_token": nextToken,
		"method":             "list_volumes",
	})

	log.Debug(messages.CONTROLLER_LIST_VOLUMES)

	disks, err := vhd.List(s.runner, s.PVStore, maxEntries, nextToken)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_LIST_VOLUMES_FAILED)
	}

	resp := &rest.ListVolumesResponse{
		// Never nil, so an empty store is sent as [] rather than null.
		Volumes:   make([]*models.GetVHDResponse, 0, len(disks.VHDs)),
		NextToken: disks.NextToken,
	}

	for i := range disks.VHDs {
		resp.Volumes = append(resp.Volumes, &disks.VHDs[i])
	}

	log.Debug(messages.CONTROLLER_VOLUMES_LISTED)

	return resp, nil
}
