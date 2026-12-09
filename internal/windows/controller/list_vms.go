//go:build windows

package controller

import (
	"github.com/sirupsen/logrus"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

func (s *controllerServer) ListVms() (*rest.ListVMResponse, error) {

	log := s.log.WithFields(logrus.Fields{
		"method": "list_vms",
	})

	log.Debug(messages.CONTROLLER_LIST_VMS)

	vms, err := vhd.GetVMs(s.runner)

	if err != nil {
		return nil, s.processError(err, log, messages.CONTROLLER_LIST_VMS_FAILED)
	}

	log.Debug(messages.CONTROLLER_VMS_LISTED)

	return vms, nil
}
