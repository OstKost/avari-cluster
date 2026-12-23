package httpapi

import (
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
)

func (c *ClientAPI) registerNodeReadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requirePermission(w, r, s, "node:read") {
			return
		}
		nodes, err := ListNodesView(r.Context(), c.Registry, c.Admin, c.Store, c.NodeID)
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "nodes unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
	})
	mux.HandleFunc("GET /api/v1/cascades", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "cascade:read") {
			return
		}
		records := []admin.CascadeRecord{}
		stale := false
		if c.Admin != nil {
			list, listStale, err := c.Admin.ListCascadesLive(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "cascades unavailable")
				return
			}
			records, stale = list, listStale
		}
		views, _ := c.Store.ListProfileViews(r.Context())
		for i := range records {
			count := 0
			canonical, ok := protocols.Canonical(records[i].Protocol)
			for _, p := range views {
				if strings.EqualFold(p.Route, "Double Hop") && ok && strings.EqualFold(p.Protocol, canonical) && !p.Revoked && p.Status != "Revoked" {
					count++
				}
			}
			records[i].ProfilesCount = count
		}
		body := map[string]any{"cascades": records, "stale": stale}
		if stale {
			body["runtime_error"] = "runtime observation unavailable; showing last known state"
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("GET /api/v1/limits", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "limit:read") {
			return
		}
		limits := []map[string]any{}
		if c.Admin != nil {
			list, err := c.Admin.ListLimits(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "limits unavailable")
				return
			}
			for _, item := range list {
				entry := map[string]any{
					"subject_type": item.SubjectType, "subject": item.Subject, "limit_key": item.LimitKey,
					"value": item.Value, "version": item.Version, "updated_at": item.UpdatedAt,
				}
				if item.Role != "" {
					entry["role"] = item.Role
				}
				if item.UserID != "" {
					entry["user_id"] = item.UserID
					if item.LimitKey == "profiles" || item.LimitKey == "keys" {
						if views, err := c.Store.ListProfileViewsForUser(r.Context(), item.UserID); err == nil {
							used := 0
							for _, v := range views {
								if !v.Revoked && v.Status != "Revoked" {
									used++
								}
							}
							entry["used"] = used
						}
					}
				}
				limits = append(limits, entry)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"limits": limits, "stale": false})
	})
	mux.HandleFunc("GET /api/v1/self/limits", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "self:limit:read", "limit:read") {
			return
		}
		view, err := SelfLimitsView(r.Context(), c.Admin, c.Store, s.ActorID, s.Role)
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "limits unavailable")
			return
		}
		writeJSON(w, http.StatusOK, view)
	})
	mux.HandleFunc("GET /api/v1/monitoring/overview", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "node:read", "audit:read") {
			return
		}
		writeJSON(w, http.StatusOK, c.monitoringOverview(r.Context()))
	})
}
