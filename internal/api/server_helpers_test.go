package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A value that cannot be encoded must surface as a 500, not as a 200 with an empty
// body. A far-future timestamp read back in a positive-offset zone is such a value.
func TestWriteJSON_EncodeFailureReturns500(t *testing.T) {
	rec := httptest.NewRecorder()

	writeJSON(rec, http.StatusOK, map[string]time.Time{"start": time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d with body %q", rec.Code, rec.Body.String())
	}
	var body Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	if body.Code != "internal_error" {
		t.Fatalf("expected internal_error, got %q", body.Code)
	}
}

// Only a request that this computer sent itself comes from loopback, also when a proxy on it
// passes on one from elsewhere.
func TestFromLoopback(t *testing.T) {
	for _, tt := range []struct {
		peer, header string
		want         bool
	}{
		{peer: "127.0.0.1:4711", want: true},
		{peer: "[::1]:4711", want: true},
		{peer: "192.168.1.5:4711"},
		{peer: "127.0.0.1:4711", header: "Forwarded"},
		{peer: "127.0.0.1:4711", header: "X-Forwarded-For"},
		{peer: "127.0.0.1:4711", header: "X-Real-IP"},
		{peer: "127.0.0.1:4711", header: "True-Client-IP"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		req.RemoteAddr = tt.peer
		if tt.header != "" {
			req.Header.Set(tt.header, "127.0.0.1")
		}
		assert.Equal(t, tt.want, fromLoopback(req), "%+v", tt)
	}
}

func decodeJSONBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()

	var value T
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&value))
	return value
}
