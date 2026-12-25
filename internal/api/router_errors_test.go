package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every error below /api/ is the JSON {code,message} error: also for a bad parameter, an unknown
// route and a wrong method.
func TestNewRouter_APIErrorsAreJSON(t *testing.T) {
	router := newTokenRouter(t, "")

	tests := []struct {
		method, target string
		wantStatus     int
		wantCode       string
		wantMessage    string
		wantAllow      []string
	}{
		{http.MethodGet, "/api/coding/sessions?limit=many", http.StatusBadRequest, "invalid_request", "parameter limit", nil},
		{http.MethodGet, "/api/nope", http.StatusNotFound, "not_found", "GET /api/nope", nil},
		{http.MethodPost, "/api/coding/status", http.StatusMethodNotAllowed, "method_not_allowed", "POST /api/coding/status", []string{"GET"}},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, nil))

			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			body := decodeJSONBody[Error](t, rec)
			assert.Equal(t, tt.wantCode, body.Code)
			assert.Contains(t, body.Message, tt.wantMessage)
			assert.Equal(t, tt.wantAllow, rec.Header().Values("Allow"))
		})
	}
}
