//go:build windows

package wineventlog

import (
	"fmt"

	"github.com/sirupsen/logrus"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/debug"
	"golang.org/x/sys/windows/svc/eventlog"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

// eventSourceKeyPrefix is where eventlog registers sources in the Application log.
const eventSourceKeyPrefix = `SYSTEM\CurrentControlSet\Services\EventLog\Application\`

type WinEventLogHook struct {
	log          debug.Log
	isRegistered bool
}

func New(isDebug bool) (*WinEventLogHook, error) {

	emptyHook := &WinEventLogHook{}

	var el debug.Log

	if isDebug {
		el = debug.New(constants.ServiceName)

	} else {

		if err := RegisterEventSource(); err != nil {
			return emptyHook, err
		}

		var err error

		el, err = eventlog.Open(constants.ServiceName)

		if err != nil {
			return emptyHook, err
		}
	}

	return &WinEventLogHook{log: el, isRegistered: true}, nil
}

func (*WinEventLogHook) Levels() []logrus.Level {
	return logrus.AllLevels
}

func (h *WinEventLogHook) Fire(e *logrus.Entry) error {

	if !h.isRegistered {
		return nil
	}

	msg, err := e.String()
	if err != nil {
		return err
	}

	switch e.Level {
	case logrus.PanicLevel, logrus.FatalLevel, logrus.ErrorLevel:
		return h.log.Error(1, msg)
	case logrus.WarnLevel:
		return h.log.Warning(1, msg)
	default:
		return h.log.Info(1, msg)
	}
}

func RegisterEventSource() error {
	return registerEventSource(constants.ServiceName)
}

// registerEventSource registers src in the Application log, unless it is
// registered already. That is the usual case: install registers the source,
// then the service calls this again each time it starts. eventlog's install
// fails for an existing source with a plain error, not a syscall errno, so
// check for the registry key first.
func registerEventSource(src string) error {
	if eventSourceRegistered(src) {
		return nil
	}

	if err := eventlog.InstallAsEventCreate(src, eventlog.Info|eventlog.Warning|eventlog.Error); err != nil {
		return fmt.Errorf("failed to register event source %q: %w", src, err)
	}

	return nil
}

func eventSourceRegistered(src string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, eventSourceKeyPrefix+src, registry.QUERY_VALUE)
	if err != nil {
		return false
	}

	_ = k.Close()

	return true
}

// UnregisterEventSource removes an event source from the Windows Event Log.
// Call this during uninstall if needed.
func UnregisterEventSource() error {
	if err := eventlog.Remove(constants.ServiceName); err != nil {
		return fmt.Errorf("failed to remove event source %q: %w", constants.ServiceName, err)
	}
	return nil
}
