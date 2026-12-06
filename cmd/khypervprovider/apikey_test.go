//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

const testKey = "0f8fad5b-d9cb-469f-a165-70867728950e"

func TestLoadApiKey(t *testing.T) {

	dir := t.TempDir()

	keyFile := filepath.Join(dir, "apikey")
	require.NoError(t, os.WriteFile(keyFile, []byte(testKey+"\r\n"), 0o600))

	emptyFile := filepath.Join(dir, "empty")
	require.NoError(t, os.WriteFile(emptyFile, []byte("  \r\n"), 0o600))

	missingFile := filepath.Join(dir, "missing")

	t.Run("flag wins over file", func(t *testing.T) {
		key, err := loadApiKey("from-flag", keyFile)
		require.NoError(t, err)
		assert.Equal(t, "from-flag", key)
	})

	t.Run("flag used when file is missing", func(t *testing.T) {
		key, err := loadApiKey("from-flag", missingFile)
		require.NoError(t, err)
		assert.Equal(t, "from-flag", key)
	})

	t.Run("file used without flag", func(t *testing.T) {
		key, err := loadApiKey("", keyFile)
		require.NoError(t, err)
		assert.Equal(t, testKey, key, "surrounding whitespace is trimmed")
	})

	t.Run("missing file is an error", func(t *testing.T) {
		_, err := loadApiKey("", missingFile)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reinstall the service")
	})

	t.Run("empty file is an error", func(t *testing.T) {
		_, err := loadApiKey("", emptyFile)
		require.Error(t, err)
	})
}

func TestWriteApiKeyFile(t *testing.T) {

	// The key directory grants access only to SYSTEM and Administrators, so
	// writing the file inside it needs an elevated token, as install has.
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an elevated process: the key directory admits only SYSTEM and Administrators")
	}

	path := filepath.Join(t.TempDir(), "khypervprovider", "apikey")

	require.NoError(t, writeApiKeyFile(path, testKey))

	t.Run("round trip", func(t *testing.T) {
		key, err := loadApiKey("", path)
		require.NoError(t, err)
		assert.Equal(t, testKey, key)
	})

	t.Run("overwrites an existing key", func(t *testing.T) {
		const newKey = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

		require.NoError(t, writeApiKeyFile(path, newKey))

		key, err := loadApiKey("", path)
		require.NoError(t, err)
		assert.Equal(t, newKey, key)
	})

	for _, p := range []string{filepath.Dir(path), path} {
		t.Run("only SYSTEM and Administrators can access "+filepath.Base(p), func(t *testing.T) {
			assertProtectedDACL(t, p)
		})
	}
}

// assertProtectedDACL checks that only SYSTEM and Administrators can access
// the file or directory at p, and that it inherits nothing from its parent.
func assertProtectedDACL(t *testing.T, p string) {
	t.Helper()

	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	require.NoError(t, err)

	control, _, err := sd.Control()
	require.NoError(t, err)
	assert.NotZero(t, control&windows.SE_DACL_PROTECTED, "DACL must not inherit from the parent")

	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	require.NotNil(t, dacl)

	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	require.NoError(t, err)
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	require.NoError(t, err)

	require.Equal(t, uint16(2), dacl.AceCount, "SDDL: %s", sd.String())

	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		require.NoError(t, windows.GetAce(dacl, i, &ace))

		assert.Equal(t, uint8(windows.ACCESS_ALLOWED_ACE_TYPE), ace.Header.AceType)

		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		assert.True(t, sid.Equals(system) || sid.Equals(admins), "unexpected trustee %s", sid.String())
	}
}
