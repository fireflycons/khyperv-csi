//go:build linux

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvOrDefaultUint32(t *testing.T) {
	const name = "HYPERV_CSI_TEST_UINT32"

	assert.Equal(t, uint32(4), envOrDefaultUint32(name, 4), "unset")

	t.Setenv(name, "64")
	assert.Equal(t, uint32(64), envOrDefaultUint32(name, 4), "values above 7 are parsed")

	t.Setenv(name, "not-a-number")
	assert.Equal(t, uint32(4), envOrDefaultUint32(name, 4), "invalid")
}

func TestEnvOrDefaultUint(t *testing.T) {
	const name = "HYPERV_CSI_TEST_UINT"

	assert.Equal(t, uint(0), envOrDefaultUint(name, 0), "unset")

	t.Setenv(name, "256")
	assert.Equal(t, uint(256), envOrDefaultUint(name, 0))

	t.Setenv(name, "-1")
	assert.Equal(t, uint(0), envOrDefaultUint(name, 0), "negative")
}

func TestEnvOrDefaultBool(t *testing.T) {
	const name = "HYPERV_CSI_TEST_BOOL"

	assert.False(t, envOrDefaultBool(name, false), "unset")

	for _, v := range []string{"true", "1", "TRUE"} {
		t.Setenv(name, v)
		assert.True(t, envOrDefaultBool(name, false), v)
	}

	t.Setenv(name, "false")
	assert.False(t, envOrDefaultBool(name, true))

	t.Setenv(name, "maybe")
	assert.True(t, envOrDefaultBool(name, true), "invalid")
}
