package powershell

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// recordingLogger is a psg.Logger that keeps every message it is given.
type recordingLogger struct {
	messages []string
}

func (r *recordingLogger) Infof(format string, v ...any) {
	r.messages = append(r.messages, "INFO "+fmt.Sprintf(format, v...))
}

func (r *recordingLogger) Errorf(format string, v ...any) {
	r.messages = append(r.messages, "ERROR "+fmt.Sprintf(format, v...))
}

func TestLogAdapter(t *testing.T) {
	rec := &recordingLogger{}
	l := &LogAdapter{Logger: rec}

	l.Infof("off by default")
	assert.Empty(t, rec.messages, "a new adapter does not log")

	l.On()
	l.Infof("info %d", 1)
	l.Errorf("error %d", 2)
	assert.Equal(t, []string{"INFO info 1", "ERROR error 2"}, rec.messages)

	l.Off()
	l.Infof("after off")
	l.Errorf("after off")
	assert.Len(t, rec.messages, 2, "Off stops logging")

	l.On()
	l.Infof("on again")
	assert.Len(t, rec.messages, 3, "On after Off logs again")
}
