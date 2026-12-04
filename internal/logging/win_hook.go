//go:build windows

package logging

import (
	"github.com/sirupsen/logrus"

	"github.com/fireflycons/hypervcsi/internal/logging/wineventlog"
)

func getLogHook(debug bool) (logrus.Hook, error) {
	return wineventlog.New(debug)
}
