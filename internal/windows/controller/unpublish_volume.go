//go:build windows

package controller

import (
	"github.com/sirupsen/logrus"

	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

func (s *controllerServer) UnpublishVolume(volumeId, nodeId string) error {

	log := s.log.WithFields(logrus.Fields{
		"volume_id": volumeId,
		"node_id":   nodeId,
		"method":    "unpublish_volume",
	})

	log.Debug(messages.CONTROLLER_UNPUBLISH_VOLUME)

	err := vhd.Detach(s.runner, s.PVStore, volumeId, nodeId)

	if err != nil {
		return s.processError(err, log, messages.CONTROLLER_UNPUBLISH_VOLUME_FAILED)
	}

	log.Info(messages.CONTROLLER_VOLUME_UNPUBLISHED)
	return nil
}
