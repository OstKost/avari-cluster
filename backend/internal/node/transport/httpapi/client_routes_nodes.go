package httpapi

import (
	"net/http"
	"sort"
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
		profileCount := 0
		if views, err := c.Store.ListProfileViews(r.Context()); err == nil {
			profileCount = len(views)
		}
		type nodeView struct {
			ID        string   `json:"id"`
			Role      string   `json:"role"`
			Address   string   `json:"address"`
			Access    string   `json:"access"`
			Protocols []string `json:"protocols"`
			Profiles  int      `json:"profiles"`
			Online    bool     `json:"online"`
			Status    string   `json:"status,omitempty"`
			Version   uint64   `json:"version,omitempty"`
			Error     string   `json:"error,omitempty"`
			registry  bool
			metadata  bool
		}
		nodes := []nodeView{}
		byID := map[string]*nodeView{}
		get := func(id string) *nodeView {
			if n, ok := byID[id]; ok {
				return n
			}
			n := &nodeView{ID: id, Address: id, Protocols: []string{}}
			byID[id] = n
			return n
		}
		if c.Registry != nil {
			records, err := c.Registry.ListNodes(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "nodes unavailable")
				return
			}
			for _, rec := range records {
				id := rec.NodeID
				if id == "" {
					id = rec.Subject
				}
				if id == "" {
					continue
				}
				n := get(id)
				n.registry = true
				n.Role = "Node"
				n.Access = "public"
				n.Status = rec.Status
				n.Online = rec.Status == "Active"
				if !n.Online {
					n.Error = "membership revoked"
				}
			}
		}
		if c.Admin != nil {
			metas, err := c.Admin.ListNodeMetadata(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "nodes unavailable")
				return
			}
			for _, m := range metas {
				n := get(m.ID)
				n.metadata = true
				n.Role, n.Address, n.Access, n.Protocols = m.Role, m.Address, m.Access, m.Protocols
				n.Version = m.Version
				if n.Status == "" || n.Status == "Active" {
					n.Status = "Applied"
				}
				if n.Online {
					n.Error = ""
				} else if n.Error == "" {
					n.Error = "identity enrollment required"
				}
			}
		}
		if c.NodeID != "" {
			self := get(c.NodeID)
			if !self.metadata {
				self.Role = "Owner"
				self.Access = "admin"
				if !self.registry {
					self.Online = true
				}
				if self.Online {
					self.Error = ""
				}
				if len(self.Protocols) == 0 {
					self.Protocols = []string{"awg", "hy2", "mieru"}
				}
				if self.Status == "" || self.Status == "Active" {
					self.Status = "Applied"
				}
			}
			self.Profiles = profileCount
			if self.Status == "" {
				self.Status = "Applied"
			}
		}
		for _, n := range byID {
			if n.Role == "" {
				n.Role = "Node"
			}
			if n.Protocols == nil {
				n.Protocols = []string{}
			}
			copy := *n
			nodes = append(nodes, copy)
		}
		sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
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
		limits := []map[string]any{}
		if c.Admin != nil {
			list, err := c.Admin.ListLimitsFor(r.Context(), s.ActorID, s.Role)
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "limits unavailable")
				return
			}
			views, _ := c.Store.ListProfileViewsForUser(r.Context(), s.ActorID)
			used := 0
			for _, v := range views {
				if !v.Revoked && v.Status != "Revoked" {
					used++
				}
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
				}
				if item.LimitKey == "profiles" || item.LimitKey == "keys" {
					entry["used"] = used
				}
				limits = append(limits, entry)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"limits": limits, "stale": false})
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
