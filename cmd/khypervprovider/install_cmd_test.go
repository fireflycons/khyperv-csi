//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreparePVDirectory(t *testing.T) {

	base := t.TempDir()
	t.Chdir(base)

	tests := []struct {
		name string
		dir  string
		want string
	}{
		{name: "relative", dir: "pv", want: filepath.Join(base, "pv")},
		{name: "relative with parent", dir: filepath.Join("a", "..", "b", "pv"), want: filepath.Join(base, "b", "pv")},
		{name: "absolute", dir: filepath.Join(base, "abs"), want: filepath.Join(base, "abs")},
		{name: "already exists", dir: "pv", want: filepath.Join(base, "pv")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := preparePVDirectory(test.dir)

			require.NoError(t, err)
			require.True(t, filepath.IsAbs(got), "%q is not absolute", got)
			require.Equal(t, test.want, got)

			info, err := os.Stat(got)
			require.NoError(t, err)
			require.True(t, info.IsDir())
		})
	}
}

func TestPreparePVDirectoryFailsWhenPathIsAFile(t *testing.T) {

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0600))

	_, err := preparePVDirectory(file)

	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot create directory")
}
