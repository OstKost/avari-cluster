package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
)

func decodeRoutingBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.Decode(new(any)) != io.EOF {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	return true
}

func (c *ClientAPI) registerRoutingProposalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/routing-proposals", func(w http.ResponseWriter, r *http.Request) {
		s, _, ok := c.Auth.AuthorizeSession(w, r, true)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "self:profile:read", "cascade:read") {
			return
		}
		if c.Admin == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		var in struct {
			CascadeID string `json:"cascade_id"`
			Kind      string `json:"kind"`
			Value     string `json:"value"`
			Action    string `json:"action"`
			Note      string `json:"note"`
		}
		if !decodeRoutingBody(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.CascadeID) == "" {
			in.CascadeID = "cascade-awg-1"
		}
		item, err := c.Admin.CreateRoutingProposal(r.Context(), s.ActorID, in.CascadeID, in.Kind, in.Value, in.Action, in.Note)
		if err != nil {
			switch {
			case errors.Is(err, admin.ErrInvalid):
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid routing rule")
			case errors.Is(err, admin.ErrLimitExceeded):
				writeAuthError(w, http.StatusConflict, "limit_exceeded", "too many pending proposals")
			default:
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposal unavailable")
			}
			return
		}
		writeClientJSON(w, http.StatusCreated, item)
	})

	mux.HandleFunc("GET /api/v1/self/routing-proposals", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "self:profile:read", "cascade:read") {
			return
		}
		if c.Admin == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		items, err := c.Admin.ListRoutingProposals(r.Context(), s.ActorID)
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"proposals": items})
	})

	mux.HandleFunc("GET /api/v1/routing-proposals", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) || !c.requireGrant(w, r, s, "cascade:read") {
			return
		}
		if c.Admin == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		items, err := c.Admin.ListRoutingProposals(r.Context(), "")
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"proposals": items})
	})

	mux.HandleFunc("POST /api/v1/routing-proposals/{id}/decide", func(w http.ResponseWriter, r *http.Request) {
		s, _, ok := c.Auth.AuthorizeSession(w, r, true)
		if !ok {
			return
		}
		if !adminRole(s.Role) || !c.requireGrant(w, r, s, "cascade:write") {
			return
		}
		if c.Admin == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		var in struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if !decodeRoutingBody(w, r, &in) {
			return
		}
		if in.Decision == "approve" {
			in.Decision = "approved"
		}
		if in.Decision == "reject" {
			in.Decision = "rejected"
		}
		item, err := c.Admin.DecideRoutingProposal(r.Context(), r.PathValue("id"), in.Decision, s.ActorID, in.Reason)
		if err != nil {
			switch {
			case errors.Is(err, admin.ErrInvalid):
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid decision")
			case errors.Is(err, admin.ErrNotFound):
				writeAuthError(w, http.StatusNotFound, "not_found", "proposal not found")
			case errors.Is(err, admin.ErrConflict):
				writeAuthError(w, http.StatusConflict, "conflict", "proposal already decided")
			default:
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposal unavailable")
			}
			return
		}
		writeClientJSON(w, http.StatusOK, item)
	})

	mux.HandleFunc("DELETE /api/v1/routing-proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, _, ok := c.Auth.AuthorizeSession(w, r, true)
		if !ok {
			return
		}
		isAdmin := adminRole(s.Role)
		if isAdmin {
			if !c.requireGrant(w, r, s, "cascade:write") {
				return
			}
		} else if !c.requireGrant(w, r, s, "self:profile:read") {
			return
		}
		if c.Admin == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposals unavailable")
			return
		}
		err := c.Admin.DeleteRoutingProposal(r.Context(), r.PathValue("id"), s.ActorID, isAdmin)
		if err != nil {
			switch {
			case errors.Is(err, admin.ErrNotFound):
				writeAuthError(w, http.StatusNotFound, "not_found", "proposal not found")
			case errors.Is(err, admin.ErrForbidden):
				writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			default:
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "routing proposal unavailable")
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
