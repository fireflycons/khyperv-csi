//go:build windows

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

const testApiKey = "0f8fad5b-d9cb-469f-a165-70867728950e" //nolint:gosec // test fixture, not a real credential

// newAuthTestRouter builds a router with the API key middleware and a stub
// handler for each kind of route the service registers.
func newAuthTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	ok := func(ctx *gin.Context) { ctx.Status(http.StatusOK) }

	router := gin.New()
	router.Use(apiKeyMiddleware(logger, testApiKey))
	router.GET("/", ok)
	router.GET("/healthz", ok)
	router.GET("/swagger/*any", ok)
	router.GET("/volumes", ok)
	router.GET("/volume/:name", ok)
	router.DELETE("/volume/:id", ok)
	router.GET("/vms", ok)
	router.GET("/healthzz", ok)

	return router
}

func TestApiKeyMiddleware(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		key    string
		want   int
	}{
		{name: "root is public", method: http.MethodGet, path: "/", want: http.StatusOK},
		{name: "healthz is public", method: http.MethodGet, path: "/healthz", want: http.StatusOK},
		{name: "swagger is public", method: http.MethodGet, path: "/swagger/index.html", want: http.StatusOK},
		{name: "volumes without key", method: http.MethodGet, path: "/volumes", want: http.StatusForbidden},
		{name: "volumes with wrong key", method: http.MethodGet, path: "/volumes", key: "wrong", want: http.StatusForbidden},
		{name: "volumes with key", method: http.MethodGet, path: "/volumes", key: testApiKey, want: http.StatusOK},
		{name: "key is case-insensitive", method: http.MethodGet, path: "/volumes", key: "0F8FAD5B-D9CB-469F-A165-70867728950E", want: http.StatusOK},
		{name: "get volume without key", method: http.MethodGet, path: "/volume/pv-1", want: http.StatusForbidden},
		{name: "delete volume without key", method: http.MethodDelete, path: "/volume/x", want: http.StatusForbidden},
		{name: "vms without key", method: http.MethodGet, path: "/vms", want: http.StatusForbidden},
		{name: "path with public prefix is not public", method: http.MethodGet, path: "/healthzz", want: http.StatusForbidden},
	}

	router := newAuthTestRouter()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, http.NoBody)
			if tt.key != "" {
				req.Header.Set(constants.ApiKeyHeader, tt.key)
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			assert.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestApiKeyMatches(t *testing.T) {
	assert.True(t, apiKeyMatches(testApiKey, testApiKey))
	assert.False(t, apiKeyMatches("", testApiKey), "empty presented key")
	assert.False(t, apiKeyMatches("", ""), "no key configured must not let an empty key through")
	assert.False(t, apiKeyMatches(testApiKey, ""), "no key configured")
	assert.False(t, apiKeyMatches(testApiKey[:10], testApiKey), "prefix of the key")
}

func TestIsPublicPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/":                   true,
		"/healthz":            true,
		"/swagger/index.html": true,
		"/swagger":            false,
		"/swaggerx":           false,
		"/volumes":            false,
		"/healthz/x":          false,
	} {
		assert.Equal(t, want, isPublicPath(path), path)
	}
}

func TestServiceLogLevel(t *testing.T) {
	assert.Equal(t, logrus.InfoLevel, serviceLogLevel(uint32(logrus.InfoLevel)))
	assert.Equal(t, logrus.DebugLevel, serviceLogLevel(uint32(logrus.DebugLevel)))
	assert.Equal(t, logrus.TraceLevel, serviceLogLevel(uint32(logrus.TraceLevel)))
	assert.Equal(t, logrus.TraceLevel, serviceLogLevel(99), "above trace is capped")
}
