package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func codingRequestTo(router http.Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// The guards hold for the coding routes.
func TestCodingRoutes_KeepTheGuards(t *testing.T) {
	router := newTokenRouter(t, "secret")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/coding/status", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	router = newTokenRouter(t, "")
	foreign := httptest.NewRequest(http.MethodDelete, "/api/coding/data", nil)
	foreign.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, foreign)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	plain := httptest.NewRequest(http.MethodPost, "/api/coding/consent", strings.NewReader(`{"agents":["codex"]}`))
	plain.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, plain)
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
}
