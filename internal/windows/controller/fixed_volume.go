//go:build windows

// NOTES:
//
// New-VHD -Fixed writes zeros over the whole file on NTFS, at about 2 seconds
// a GB. On the runner it would hold up every other call for minutes, so a
// fixed volume is made in the background instead, as a copy is, by a
// powershell.exe of its own. While it runs, CreateVolume returns ABORTED, and
// external-provisioner calls again until it gets the volume.
//
// The disk is made at .copying\volumes\<name>;<job id>.vhdx, then renamed to
// <name>;<id>.vhdx in the PV store.
//
// New-VHD's work is done by the Hyper-V management service, so killing the
// process when the job is canceled doesn't stop it: the file stays in use
// until the management service has written it all. The next call for the
// same name, or the next start of the service, then removes it.

package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

// startFixedVolume starts making a fixed volume, and returns ABORTED for the
// provisioner to call again, or the error that stopped it. The caller holds
// copyMu.
func (s *controllerServer) startFixedVolume(name string, size int64, options rest.VolumeOptions, log *logrus.Entry) error {

	if err := vhd.ConfirmCapacity(s.runner, s.PVStore, size); err != nil {
		return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
	}

	// A disk left by an earlier run is incomplete: start again
	for _, f := range findCopyFiles(s.copyingVolumes(), name, "") {
		if err := os.Remove(f.path); err != nil {
			return s.processError(rest.NewError(codes.Internal, err.Error()), log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
		}
	}

	jobID := uuid.NewString()

	err := s.copies.Start(filecopy.Job{
		ID:  jobID,
		Tmp: filepath.Join(s.copyingVolumes(), copyFileName(name, jobID)),
		Write: func(ctx context.Context, tmp string) error {
			return s.newFixedDisk(ctx, tmp, size, options)
		},
		After: func(_ context.Context, tmp string) (string, error) {
			vol, err := vhd.GetByPath(s.runner, tmp)

			if err != nil {
				return "", err
			}

			return filepath.Join(s.PVStore, copyFileName(name, vol.DiskIdentifier)), nil
		},
	})

	if err != nil {
		return s.processError(err, log, messages.CONTROLLER_CREATE_VOLUME_FAILED)
	}

	s.volumeJobs[name] = jobID

	log.WithField("job_id", jobID).Info(messages.CONTROLLER_FIXED_VOLUME_STARTED)

	return copyInProgress(name)
}

// newFixedDisk makes a fixed VHDX at path with New-VHD, in a Windows
// PowerShell process of its own, which is killed if ctx ends.
func newFixedDisk(ctx context.Context, path string, size int64, options rest.VolumeOptions) error {

	script, err := fixedDiskScript(path, size, options)

	if err != nil {
		return err
	}

	//nolint:gosec // the script is built from the cmdlet builder, which quotes every value
	cmd := exec.CommandContext(ctx, windowsPowerShell(), "-NoProfile", "-NonInteractive", "-EncodedCommand", encodeCommand(script))

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return fmt.Errorf("New-VHD -Fixed failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return nil
}

// fixedDiskScript returns the script that makes the fixed disk. Any error
// stops it, so that the process exits with a nonzero code.
func fixedDiskScript(path string, size int64, options rest.VolumeOptions) (string, error) {

	args := map[string]any{
		"Path":      path,
		"Fixed":     nil,
		"SizeBytes": size,
	}

	if options.LogicalSectorSize != 0 {
		args["LogicalSectorSizeBytes"] = options.LogicalSectorSize
	}

	if options.PhysicalSectorSize != 0 {
		args["PhysicalSectorSizeBytes"] = options.PhysicalSectorSize
	}

	c := powershell.NewCmdlet("New-VHD", args)

	if c.Err != nil {
		return "", c.Err
	}

	return "$ErrorActionPreference = 'Stop'; " + c.FullCommand + " | Out-Null", nil
}

// encodeCommand encodes a script for -EncodedCommand: base64 of UTF-16LE.
// The process gets no quoted text to parse.
func encodeCommand(script string) string {

	var b []byte

	for _, u := range utf16.Encode([]rune(script)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}

	return base64.StdEncoding.EncodeToString(b)
}

// windowsPowerShell returns the path of powershell.exe, which the service's
// runners also use.
func windowsPowerShell() string {

	root := os.Getenv("SystemRoot")

	if root == "" {
		root = `C:\Windows`
	}

	return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}
