package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/config"
)

// TestNewRouter_HostOriginGuard drives the production router, so it pins the
// guard ahead of the bearer token check: a DNS rebinding page or a cross-site
// form gets 403 whether or not it carries a credential.
func TestNewRouter_HostOriginGuard(t *testing.T) {
	t.Parallel()

	const token = "host-origin-token"
	cfg := &config.Config{AgentsOff: true, Server: config.ServerConfig{
		Host:         "10.0.0.5",
		AllowedHosts: []string{"crossrig.example.com"},
		AuthToken:    token,
	}}
	sessions := coding.NewService(filepath.Join(t.TempDir(), "coding.db"))
	t.Cleanup(func() { assert.NoError(t, sessions.Close()) })
	router := NewRouter(newConfiguredServer(fxtest.NewLifecycle(t), cfg, "", sessions))

	tests := []struct {
		name        string
		method      string
		path        string
		host        string
		origin      string
		contentType string
		body        string
		bearer      bool
		want        int
	}{
		{
			name: "rebinding page changes the settings", method: http.MethodPut, path: "/api/coding/settings",
			host: "evil.example:8080", origin: "http://evil.example:8080", contentType: "application/json",
			body: `{"hide_text":true}`, want: http.StatusForbidden,
		},
		{
			name: "cross-site write with the token", method: http.MethodPut, path: "/api/coding/settings",
			host: "10.0.0.5:8080", origin: "http://evil.example", contentType: "text/plain",
			body: `{"hide_text":true}`, bearer: true, want: http.StatusForbidden,
		},
		{
			name: "text plain write", method: http.MethodPut, path: "/api/coding/settings",
			host: "10.0.0.5:8080", contentType: "text/plain", body: `{"hide_text":true}`,
			bearer: true, want: http.StatusUnsupportedMediaType,
		},
		{
			name: "same-origin web ui deletes the data", method: http.MethodDelete, path: "/api/coding/data",
			host: "crossrig.example.com", origin: "https://crossrig.example.com", bearer: true, want: http.StatusNoContent,
		},
		{
			name: "client without origin", method: http.MethodGet, path: "/api/coding/status",
			host: "10.0.0.5:8080", bearer: true, want: http.StatusOK,
		},
		{
			name: "health probe by address", method: http.MethodGet, path: "/api/health",
			host: "10.9.9.9:8080", want: http.StatusOK,
		},
		{
			name: "health head probe by address", method: http.MethodHead, path: "/api/health",
			host: "10.9.9.9:8080", want: http.StatusOK,
		},
		{
			name: "web ui on foreign host", method: http.MethodGet, path: "/",
			host: "evil.example", bearer: true, want: http.StatusForbidden,
		},
		{
			name: "bind host reaches the token check", method: http.MethodGet, path: "/api/coding/status",
			host: "10.0.0.5:8080", want: http.StatusUnauthorized,
		},
		{
			name: "allowed host reaches the token check", method: http.MethodGet, path: "/api/coding/status",
			host: "crossrig.example.com", origin: "https://crossrig.example.com", want: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Host = tt.host
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			if tt.bearer {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}

// Every API route sits behind the guard: a DNS rebinding page or a page of another site can't read
// the sessions, change the setup of an agent, or start one.
func TestNewRouter_HostOriginGuardsEveryRoute(t *testing.T) {
	router := newTokenRouter(t, "")
	routes, ok := router.(chi.Routes)
	require.True(t, ok)
	param := regexp.MustCompile(`\{[^}]+\}`)
	checked := 0
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/api/coding/") {
			return nil
		}
		checked++
		for _, page := range []struct{ host, origin, code string }{
			{host: "evil.example", code: "host_not_allowed"},
			{host: "example.com", origin: "http://evil.example", code: "origin_not_allowed"},
		} {
			req := httptest.NewRequest(method, param.ReplaceAllString(route, "s1"), strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Host = page.host
			if page.origin != "" {
				req.Header.Set("Origin", page.origin)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s from %+v", method, route, page)
			assert.Contains(t, rec.Body.String(), page.code, "%s %s", method, route)
		}
		return nil
	})
	require.NoError(t, err)
	assert.Greater(t, checked, 40)
}
