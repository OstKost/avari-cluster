package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// V08Authorizer checks a v0.8 action and returns the authenticated account or
// actor id. For self actions targetAccountID is empty and the returned id is
// the caller's own account. For admin actions the returned id is the actor.
type V08Authorizer interface {
	AuthorizeV08(ctx context.Context, r *http.Request, action, targetAccountID string) (string, error)
}

var ErrV08Forbidden = errors.New("v0.8 action forbidden")

type v08ErrorBody struct {
	Error struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details,omitempty"`
	} `json:"error"`
}

func writeV08Error(w http.ResponseWriter, status int, code, message string) {
	var body v08ErrorBody
	body.Error.Code = code
	body.Error.Message = message
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeV08JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeV08JSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType := r.Header.Get("Content-Type")
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	if strings.TrimSpace(mediaType) != "application/json" {
		writeV08Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "JSON required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		return false
	}
	return true
}

func authorizeV08(w http.ResponseWriter, r *http.Request, auth V08Authorizer, action, target string) (string, bool) {
	if auth == nil {
		writeV08Error(w, http.StatusForbidden, "forbidden", "forbidden")
		return "", false
	}
	id, err := auth.AuthorizeV08(r.Context(), r, action, target)
	if err != nil {
		if errors.Is(err, ErrV08Forbidden) {
			writeV08Error(w, http.StatusForbidden, "forbidden", "forbidden")
		} else {
			writeV08Error(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		}
		return "", false
	}
	if id == "" && (strings.HasPrefix(action, "self:") || action == "usage:reconcile" || action == "billing:close") {
		writeV08Error(w, http.StatusForbidden, "forbidden", "forbidden")
		return "", false
	}
	return id, true
}

func validPeriodID(id string) bool {
	if len(id) != 7 || id[4] != '-' {
		return false
	}
	for i, c := range id {
		if i == 4 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	month := int(id[5]-'0')*10 + int(id[6]-'0')
	return month >= 1 && month <= 12
}
