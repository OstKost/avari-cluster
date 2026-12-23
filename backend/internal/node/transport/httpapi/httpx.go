package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

const defaultBodyLimit = 96 << 10

// writeJSON is the single JSON response writer for session/API handlers: it
// always marks responses as non-cacheable.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// decodeRequest reads one strict JSON object from the request body.
func decodeRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeRequestLimit(w, r, dst, defaultBodyLimit, true)
}

// decodeRequestLimit reads a strict JSON object with an explicit body limit.
// requireJSON enforces Content-Type: application/json when true.
func decodeRequestLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64, requireJSON bool) bool {
	if requireJSON {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			writeAuthError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "JSON required")
			return false
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	return true
}

// decodeStrict decodes a raw JSON payload already extracted from an envelope.
func decodeStrict(raw []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}
