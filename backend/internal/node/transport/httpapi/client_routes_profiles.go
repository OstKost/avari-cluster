package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

func (c *ClientAPI) registerProfileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requirePermission(w, r, s, "profile:read") {
			return
		}
		views, err := c.Store.ListProfileViews(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "profiles unavailable")
			return
		}
		if views == nil {
			views = []storage.ProfileView{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"owner_id":  c.NodeID,
			"stale":     false,
			"profiles":  views,
			"synced_at": c.now().UTC().Format(time.RFC3339),
		})
	})
	mux.HandleFunc("GET /api/v1/self/profiles", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "self:profile:read", "profile:read") {
			return
		}
		views, err := c.Store.ListProfileViewsForUser(r.Context(), s.ActorID)
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "profiles unavailable")
			return
		}
		if views == nil {
			views = []storage.ProfileView{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"owner_id":  c.NodeID,
			"stale":     false,
			"profiles":  views,
			"synced_at": c.now().UTC().Format(time.RFC3339),
		})
	})
	mux.HandleFunc("GET /api/v1/self/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "self:profile:read", "profile:read") {
			return
		}
		view, err := c.Store.ProfileView(r.Context(), r.PathValue("id"))
		if errors.Is(err, storage.ErrNotFound) {
			writeAuthError(w, http.StatusNotFound, "not_found", "profile not found")
			return
		}
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "profile unavailable")
			return
		}
		if view.UserID != s.ActorID && !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		writeJSON(w, http.StatusOK, view)
	})
	mux.HandleFunc("GET /api/v1/self/availability", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "self:profile:read", "profile:read") {
			return
		}
		writeJSON(w, http.StatusOK, AvailabilityView(r.Context(), c.NodeID, c.Admin, c.Registry, c.now()))
	})
}
