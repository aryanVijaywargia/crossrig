package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// writeJSON encodes v before it writes the status, so a value that cannot be encoded
// (a time past year 9999) becomes a 500 instead of a success status with no body.
func writeJSON(w http.ResponseWriter, status int, v any) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		slog.Error("encode JSON response", "status", status, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to encode the response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	resp := Error{
		Code:    code,
		Message: message,
	}
	writeJSON(w, status, resp)
}

func decodeJSONRequest(w http.ResponseWriter, r *http.Request, dest any) bool {
	if err := json.NewDecoder(r.Body).Decode(dest); isMaxBytesError(err) {
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "The request body is too large")
		return false
	} else if timeErr := (*time.ParseError)(nil); errors.As(err, &timeErr) {
		writeError(w, http.StatusBadRequest, "invalid_json", fmt.Sprintf("%q is not an RFC 3339 time, such as 2026-12-01T00:00:00Z", timeErr.Value))
		return false
	} else if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Failed to parse request body: "+err.Error())
		return false
	}
	return true
}

// isMaxBytesError checks if the error is from MaxBytesReader exceeding the limit.
func isMaxBytesError(err error) bool {
	if err == nil {
		return false
	}
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return true
	}
	return strings.Contains(err.Error(), "request body too large")
}

func normalizeLimit(limitParam *int, defaultLimit, maxLimit int32) int32 {
	limit := defaultLimit
	if limitParam != nil {
		limit = int32(*limitParam)
	}
	if limit < 1 {
		limit = 1
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	return limit
}

// writeParamError answers a parameter that the generated binding cannot read, such as a
// malformed UUID or time, with the JSON error. The binding's default was a text/plain
// body.
func writeParamError(w http.ResponseWriter, _ *http.Request, err error) {
	writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
}
