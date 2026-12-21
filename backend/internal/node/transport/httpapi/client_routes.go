package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// ClientAPI exposes the session-authenticated Web Admin/Web ЛК/TMA read and
// self routes required by the client SDK. Mutations go through
// POST /api/v1/session/commands.
type ClientReadRegistry interface {
	ListGrantV3(context.Context, string, string) ([]trust.GrantV3Record, error)
	ListNodes(context.Context) ([]trust.NodeRecord, error)
	HasActiveGrant(context.Context, string, string, time.Time) (bool, error)
}

type ClientAPI struct {
	Auth            *AuthService
	Store           *storage.Store
	Catalog         *catalog.Catalog
	Registry        ClientReadRegistry
	Freshness       *trust.Freshness
	NodeID          string
	ClusterID       string
	CollectorURL    string
	CollectorToken  string
	HTTPClient      *http.Client
	Now             func() time.Time
	OperatorAllowed func(*http.Request) bool
}

func (c *ClientAPI) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *ClientAPI) session(w http.ResponseWriter, r *http.Request) (session.Session, bool) {
	s, _, ok := c.Auth.AuthorizeSession(w, r, false)
	return s, ok
}

func adminRole(role string) bool { return role == "web-admin" || role == "desktop-admin" }

func writeClientJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// requireGrant enforces an active session grant action for read routes. The
// Registry is always configured in production composition; nil is tolerated
// only by focused unit fixtures.
type roleGrantChecker interface {
	HasActiveGrantForRole(context.Context, string, string, string, time.Time) (bool, error)
}

func (c *ClientAPI) requireGrant(w http.ResponseWriter, r *http.Request, s session.Session, actions ...string) bool {
	if c.Registry == nil {
		return true
	}
	for _, action := range actions {
		var ok bool
		var err error
		if checker, supported := c.Registry.(roleGrantChecker); supported {
			ok, err = checker.HasActiveGrantForRole(r.Context(), s.ActorID, s.Role, action, c.now())
		} else {
			ok, err = c.Registry.HasActiveGrant(r.Context(), s.ActorID, action, c.now())
		}
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "grant store unavailable")
			return false
		}
		if ok {
			return true
		}
	}
	writeAuthError(w, http.StatusForbidden, "forbidden", "grant required")
	return false
}

func RegisterClientRoutes(mux *http.ServeMux, c *ClientAPI) error {
	if mux == nil || c == nil || c.Auth == nil || c.Store == nil {
		return errors.New("client API dependencies are required")
	}
	mux.HandleFunc("GET /api/v1/operations/session-probe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if c.OperatorAllowed != nil && c.OperatorAllowed(r) {
			writeAuthError(w, http.StatusNotFound, "not_found", "operation not found")
			return
		}
		if c.Auth.AuthenticateSessionRequest(r) {
			writeAuthError(w, http.StatusNotFound, "not_found", "operation not found")
			return
		}
		writeAuthError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
	})
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		grants := []trust.GrantV3Record{}
		if c.Registry != nil {
			list, err := c.Registry.ListGrantV3(r.Context(), s.ActorID, s.Role)
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "grants unavailable")
				return
			}
			if list != nil {
				grants = list
			}
		}
		writeClientJSON(w, http.StatusOK, map[string]any{
			"actor_id": s.ActorID,
			"role":     s.Role,
			"node_id":  s.NodeID,
			"cluster":  s.ClusterID,
			"grants":   grants,
		})
	})
	mux.HandleFunc("GET /api/v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requireGrant(w, r, s, "profile:read") {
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
		writeClientJSON(w, http.StatusOK, map[string]any{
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
		if !c.requireGrant(w, r, s, "self:profile:read", "profile:read") {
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
		writeClientJSON(w, http.StatusOK, map[string]any{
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
		if !c.requireGrant(w, r, s, "self:profile:read", "profile:read") {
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
		writeClientJSON(w, http.StatusOK, view)
	})
	mux.HandleFunc("GET /api/v1/self/availability", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "self:profile:read", "profile:read") {
			return
		}
		now := c.now().UTC()
		writeClientJSON(w, http.StatusOK, map[string]any{
			"checked_at": now.Format(time.RFC3339),
			"stale":      false,
			"servers": []map[string]any{{
				"id": c.NodeID, "name": c.NodeID, "status": "Available",
				"at": now.Format(time.RFC3339), "source": "Local",
			}},
		})
	})
	mux.HandleFunc("GET /api/v1/audit", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "audit:read") {
			return
		}
		opID := r.URL.Query().Get("operation_id")
		if opID == "" || len(opID) > 128 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "operation_id required")
			return
		}
		var after int64
		if raw := r.URL.Query().Get("after"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid after")
				return
			}
			after = n
		}
		events, err := c.Store.Audit(r.Context(), opID, after, 100)
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "audit unavailable")
			return
		}
		entries := make([]map[string]any, 0, len(events))
		for _, ev := range events {
			entries = append(entries, map[string]any{
				"id":           strconv.FormatInt(ev.Sequence, 10),
				"operation_id": opID,
				"actor_id":     ev.Actor,
				"action":       ev.Action,
				"target":       ev.Profile,
				"result":       ev.Outcome,
				"at":           ev.At,
				"detail":       ev.Stage,
			})
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"entries": entries})
	})
	mux.HandleFunc("GET /api/v1/membership", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "membership:read") {
			return
		}
		memberships := []trust.NodeRecord{}
		if c.Registry != nil {
			list, err := c.Registry.ListNodes(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "membership unavailable")
				return
			}
			if list != nil {
				memberships = list
			}
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"memberships": memberships, "stale": false})
	})
	mux.HandleFunc("GET /api/v1/trust", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "trust:read") {
			return
		}
		now := c.now().UTC()
		fresh, valid, version := false, now, int64(0)
		if c.Freshness != nil {
			if f, until, count, err := c.Freshness.Status(r.Context()); err == nil {
				fresh, valid, version = f, until, count
			}
		}
		staleReason := "trust checkpoint required"
		if fresh {
			staleReason = ""
		}
		resp := map[string]any{
			"cluster": c.ClusterID, "fresh": fresh,
			"checked_at": now.Format(time.RFC3339), "valid_until": valid.Format(time.RFC3339),
			"checkpoint_version": version, "authority": c.ClusterID,
		}
		if staleReason != "" {
			resp["stale_reason"] = staleReason
		}
		writeClientJSON(w, http.StatusOK, resp)
	})
	mux.HandleFunc("GET /api/v1/grants", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "grant:read") {
			return
		}
		grants := []trust.GrantV3Record{}
		if c.Registry != nil {
			actorID := s.ActorID
			role := s.Role
			if adminRole(s.Role) {
				actorID = ""
				role = ""
			}
			list, err := c.Registry.ListGrantV3(r.Context(), actorID, role)
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "grants unavailable")
				return
			}
			if list != nil {
				grants = list
			}
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"grants": grants})
	})
	mux.HandleFunc("GET /api/v1/nodes", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requireGrant(w, r, s, "node:read") {
			return
		}
		profileCount := 0
		if views, err := c.Store.ListProfileViews(r.Context()); err == nil {
			profileCount = len(views)
		}
		nodes := []map[string]any{}
		seen := map[string]bool{}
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
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				role := "Node"
				access := "public"
				protocols := []string{}
				profiles := 0
				if id == c.NodeID {
					role = "Owner"
					access = "admin"
					protocols = []string{"awg", "hy2", "mieru", "vless+reality"}
					profiles = profileCount
				}
				online := rec.Status == "Active"
				node := map[string]any{"id": id, "role": role, "address": id, "access": access, "protocols": protocols, "profiles": profiles, "online": online}
				if !online {
					node["error"] = "membership revoked"
				}
				nodes = append(nodes, node)
			}
		}
		if !seen[c.NodeID] && c.NodeID != "" {
			nodes = append([]map[string]any{{
				"id": c.NodeID, "role": "Owner", "address": c.NodeID, "access": "admin",
				"protocols": []string{"awg", "hy2", "mieru", "vless+reality"}, "profiles": profileCount, "online": true,
			}}, nodes...)
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
	})
	mux.HandleFunc("GET /api/v1/cascades", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "cascade:read") {
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"cascades": []any{}})
	})
	mux.HandleFunc("GET /api/v1/requests", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "request:read") {
			return
		}
		if c.Auth.Accounts == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "registrations unavailable")
			return
		}
		requests, err := c.Auth.listRegistrationRequests(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "registrations unavailable")
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"requests": requests})
	})
	mux.HandleFunc("GET /api/v1/roles", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "user:read", "role:assign") {
			return
		}
		servers := []map[string]any{}
		serverIDs := []string{}
		if c.Registry != nil {
			if records, err := c.Registry.ListNodes(r.Context()); err == nil {
				for _, rec := range records {
					id := rec.NodeID
					if id == "" {
						id = rec.Subject
					}
					if id == "" {
						continue
					}
					serverIDs = append(serverIDs, id)
					servers = append(servers, map[string]any{"id": id, "name": id})
				}
			}
		}
		roles := []map[string]any{
			{"id": "web-admin", "name": "Web Admin", "description": "Администратор Web Admin", "servers": serverIDs, "limits": map[string]any{}, "assignable": true},
			{"id": "desktop-admin", "name": "Desktop Admin", "description": "Администратор Desktop", "servers": serverIDs, "limits": map[string]any{}, "assignable": false},
			{"id": "user", "name": "Пользователь", "description": "Web ЛК и TMA", "servers": serverIDs, "limits": map[string]any{}, "assignable": true},
		}
		accounts, err := c.Auth.listRoleAccounts(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "accounts unavailable")
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"roles": roles, "servers": servers, "accounts": accounts, "stale": false})
	})
	mux.HandleFunc("GET /api/v1/billing", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "billing:read") {
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{
			"summary": map[string]any{"balance": 0, "currency": "RUB", "breakdown": []any{}},
			"topups":  []any{},
		})
	})
	mux.HandleFunc("GET /api/v1/monitoring/overview", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requireGrant(w, r, s, "node:read", "audit:read") {
			return
		}
		writeClientJSON(w, http.StatusOK, c.monitoringOverview(r.Context()))
	})
	return nil
}

// VerifyGrantV3 checks a session command grant at admission for handlers that
// do not pass through commands.Service (catalog/admin/self reads).
func (a *AuthService) verifySessionGrant(ctx context.Context, token string, cmd trust.SessionCommand, role string) error {
	if a.VerifyGrant == nil {
		return trust.ErrUnauthorized
	}
	return a.VerifyGrant(ctx, token, cmd, role)
}

var _ = strings.TrimSpace
