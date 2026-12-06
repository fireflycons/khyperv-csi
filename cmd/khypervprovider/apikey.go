//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

const (
	// protectedDirSDDL gives SYSTEM and Administrators full control of a
	// directory and what is created in it, and no one else any access.
	// "P" stops permissions being inherited from the parent.
	protectedDirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

	// protectedFileSDDL is the same for a single file.
	protectedFileSDDL = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"

	// Go's file modes do not control access on Windows; the DACLs above do.
	protectedDirMode  os.FileMode = 0o700
	protectedFileMode os.FileMode = 0o600
)

// apiKeyFilePath returns the path of the file the API key is stored in:
// %ProgramData%\khypervprovider\apikey.
func apiKeyFilePath() (string, error) {
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", fmt.Errorf("cannot locate ProgramData folder: %w", err)
	}

	return filepath.Join(programData, constants.ServiceName, constants.ApiKeyFileName), nil
}

// writeApiKeyFile stores the API key at path, readable only by SYSTEM and
// Administrators. The directory is locked down before the file is written,
// so a new file inherits the restricted permissions from the start.
func writeApiKeyFile(path, key string) error {
	dir := filepath.Dir(path)

	if err := os.MkdirAll(dir, protectedDirMode); err != nil {
		return fmt.Errorf("cannot create directory %s: %w", dir, err)
	}

	if err := setProtectedDACL(dir, protectedDirSDDL); err != nil {
		return fmt.Errorf("cannot set permissions on %s: %w", dir, err)
	}

	if err := os.WriteFile(path, []byte(key), protectedFileMode); err != nil {
		return fmt.Errorf("cannot write API key file %s: %w", path, err)
	}

	if err := setProtectedDACL(path, protectedFileSDDL); err != nil {
		return fmt.Errorf("cannot set permissions on %s: %w", path, err)
	}

	return nil
}

// loadApiKey returns the API key the service should require. A key given with
// --api-key wins, so services installed by earlier versions keep working.
// Otherwise the key is read from the file at path.
func loadApiKey(flagValue, path string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("no API key: --api-key was not given and %s does not exist; reinstall the service", path)
		}

		return "", fmt.Errorf("cannot read API key file %s: %w", path, err)
	}

	key := strings.TrimSpace(string(content))
	if key == "" {
		return "", fmt.Errorf("API key file %s is empty; reinstall the service", path)
	}

	return key, nil
}

// setProtectedDACL replaces the DACL of the file or directory at path with the
// one in sddl, and stops it inheriting permissions from its parent.
func setProtectedDACL(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("invalid security descriptor %q: %w", sddl, err)
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("cannot read DACL from %q: %w", sddl, err)
	}

	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}
