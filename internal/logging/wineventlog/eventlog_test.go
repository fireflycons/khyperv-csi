//go:build windows

package wineventlog

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/eventlog"
)

func TestRegisterEventSource(t *testing.T) {

	// Event sources live under HKLM, which only an elevated process can write.
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an elevated process: event sources are registered under HKLM")
	}

	src := "khypervprovider-test-" + uuid.NewString()

	t.Cleanup(func() {
		_ = eventlog.Remove(src)
	})

	require.False(t, eventSourceRegistered(src))

	require.NoError(t, registerEventSource(src), "first registration, as install does")
	require.True(t, eventSourceRegistered(src))

	// The service registers again every time it starts. This used to fail,
	// and the service then logged nothing to the event log.
	require.NoError(t, registerEventSource(src), "registering an existing source")
}
