package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
)

// newTokenRouter builds the router of a server without a session, which asks for token.
func newTokenRouter(t *testing.T, token string) http.Handler {
	t.Helper()
	sessions := coding.NewService(filepath.Join(t.TempDir(), "coding.db"))
	t.Cleanup(func() { assert.NoError(t, sessions.Close()) })
	server := NewServer(sessions)
	server.authToken = token
	return newTestRouter(server)
}

// newTestRouter builds the production router for requests from
// httptest.NewRequest, whose Host is example.com when the target is a bare
// path. The server answers that host, as CROSSRIG_ALLOWED_HOSTS would make it.
func newTestRouter(server *Server) http.Handler {
	server.allowedHosts = []string{"example.com"}
	return NewRouter(server)
}

// With CROSSRIG_AUTH_TOKEN set, the API needs the bearer token. Only the health probe and the
// console's page reads stay open.
func TestNewRouter_TokenGuardsTheAPI(t *testing.T) {
	const token = "router-auth-token"
	router := newTokenRouter(t, token)

	for _, route := range []struct {
		method, target string
		want           int
	}{
		{http.MethodGet, "/api/coding/status", http.StatusOK},
		{http.MethodDelete, "/api/coding/data", http.StatusNoContent},
		{http.MethodGet, "/api/unknown", http.StatusNotFound},
		{http.MethodPost, "/agents", http.StatusMethodNotAllowed},
	} {
		for header, value := range map[string]string{"": "", "Authorization": "Bearer wrong-token", "X-API-Key": token} {
			req := httptest.NewRequest(route.method, route.target, http.NoBody)
			if header != "" {
				req.Header.Set(header, value)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusUnauthorized, rec.Code, "%s %s with %q", route.method, route.target, header)
		}

		req := httptest.NewRequest(route.method, route.target, http.NoBody)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, route.want, rec.Code, "%s %s: %s", route.method, route.target, rec.Body.String())
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
}

// A browser cannot send a bearer token on a page load, so with
// CROSSRIG_AUTH_TOKEN set the console's pages and assets still load without
// it. They hold no data: the console then sends the token on every API call.
func TestNewRouter_TokenLeavesConsolePagesOpen(t *testing.T) {
	router := newTokenRouter(t, "router-auth-token")

	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/", nil),
		httptest.NewRequest(http.MethodHead, "/", nil),
		httptest.NewRequest(http.MethodGet, "/agents/sessions/s1", nil),
		httptest.NewRequest(http.MethodGet, "/assets/index.js", nil),
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.NotEqual(t, http.StatusUnauthorized, rec.Code, req.Method+" "+req.URL.Path)
	}
}

// The page-read exemption in middleware.BearerToken holds only while every API route lives
// under /api/: a route mounted anywhere else would answer a GET without the token.
func TestNewRouter_EveryAPIRouteLivesUnderAPI(t *testing.T) {
	routes, ok := newTokenRouter(t, "").(chi.Routes)
	require.True(t, ok)

	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		assert.Truef(t, route == "/*" || strings.HasPrefix(route, "/api/"), "%s %s", method, route)
		return nil
	})
	require.NoError(t, err)
}
