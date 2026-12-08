//go:build windows && live

package live

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	psg "github.com/fireflycons/go-powershell"
	"github.com/fireflycons/go-powershell/backend"
)

// hostSession runs script blocks on the Hyper-V host through one long-lived
// Windows PowerShell and one PSSession, which saves the second or two that
// opening a session costs on each call.
type hostSession struct {
	mu sync.Mutex
	sh psg.Shell
}

var computerName = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

func newHostSession(credPath, computer string) (*hostSession, error) {
	if !computerName.MatchString(computer) {
		return nil, fmt.Errorf("invalid host name %q", computer)
	}

	sh, err := psg.New(&backend.Local{})
	if err != nil {
		return nil, fmt.Errorf("starting PowerShell: %w", err)
	}

	h := &hostSession{sh: sh}

	// The session is kept in global variables of the local shell. run opens
	// it again if it has broken, such as after the host's WinRM restarted.
	err = h.exec(fmt.Sprintf(`
$liveComputer = %s
$liveCred = Import-Clixml -LiteralPath %s
$liveSession = New-PSSession -ComputerName $liveComputer -Credential $liveCred -ErrorAction Stop
`, psQuote(computer), psQuote(credPath)))
	if err != nil {
		h.close()
		return nil, err
	}

	return h, nil
}

// run runs script on the host and returns its output objects as JSON, one
// element each. The script sees args, encoded as JSON, as $a. It runs with
// $ErrorActionPreference = 'Stop', so any error fails the call.
func (h *hostSession) run(script string, args any) ([]json.RawMessage, error) {
	if args == nil {
		args = struct{}{}
	}
	argJSON, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}

	out, err := h.execOutput(fmt.Sprintf(`
if ($liveSession.State -ne 'Opened') {
    Remove-PSSession $liveSession -ErrorAction SilentlyContinue
    $liveSession = New-PSSession -ComputerName $liveComputer -Credential $liveCred -ErrorAction Stop
}
$liveArgs = %s | ConvertFrom-Json
$liveOut = Invoke-Command -Session $liveSession -ErrorAction Stop -ArgumentList $liveArgs -ScriptBlock {
    param($a)
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    ConvertTo-Json -InputObject @(& {
%s
    }) -Depth 6 -Compress
}
[Console]::Out.WriteLine([string]$liveOut)
`, psQuote(string(argJSON)), script))
	if err != nil {
		return nil, err
	}

	var objs []json.RawMessage
	if err := json.Unmarshal([]byte(out), &objs); err != nil {
		return nil, fmt.Errorf("decoding the host's output %q: %w", out, err)
	}
	return objs, nil
}

// hostOne runs script on the host and decodes its single output object.
func hostOne[T any](h *hostSession, script string, args any) (T, error) {
	var v T

	objs, err := h.run(script, args)
	if err != nil {
		return v, err
	}
	if len(objs) != 1 {
		return v, fmt.Errorf("the host returned %d objects, not one", len(objs))
	}

	err = json.Unmarshal(objs[0], &v)
	return v, err
}

// hostAll runs script on the host and decodes all its output objects.
func hostAll[T any](h *hostSession, script string, args any) ([]T, error) {
	objs, err := h.run(script, args)
	if err != nil {
		return nil, err
	}

	all := make([]T, len(objs))
	for i, o := range objs {
		if err := json.Unmarshal(o, &all[i]); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// hostDo runs script on the host for its effect.
func hostDo(h *hostSession, script string, args any) error {
	_, err := h.run(script, args)
	return err
}

func (h *hostSession) exec(script string) error {
	_, err := h.execOutput(script)
	return err
}

// execOutput runs a script in the local shell. The shell takes one line, so
// the script goes as base64 to Invoke-Expression, which also keeps any
// quoting in it away from the command line.
func (h *hostSession) execOutput(script string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	encoded := base64.StdEncoding.EncodeToString([]byte(script))
	stdout, stderr, err := h.sh.Execute(
		"Invoke-Expression ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + encoded + "')))")
	if err != nil {
		// The error repeats the encoded command: the message is in stderr.
		if msg := strings.TrimSpace(stderr); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout), nil
}

func (h *hostSession) close() {
	_ = h.exec(`if ($liveSession) { Remove-PSSession $liveSession -ErrorAction SilentlyContinue }`)
	_ = h.sh.Exit()
}

// psQuote quotes s as a PowerShell single-quoted string.
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
