package common_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fireflycons/hypervcsi/internal/common"
)

func TestRedact(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "empty",
			input: "",
			want:  "",
		},
		{
			name:  "short secret is hidden completely",
			input: "hunter2",
			want:  "{REDACTED}",
		},
		{
			name:  "UUID API key keeps only its last 4 characters",
			input: "0f8fad5b-d9cb-469f-a165-70867728950e",
			want:  "{REDACTED}950e",
		},
		{
			name:  "long secret keeps only its last 4 characters",
			input: "-----BEGIN CERTIFICATE-----MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA-----END CERTIFICATE-----",
			want:  "{REDACTED}----",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, common.Redact(tt.input))
		})
	}
}
