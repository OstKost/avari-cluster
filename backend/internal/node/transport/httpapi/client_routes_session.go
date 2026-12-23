package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

func (c *ClientAPI) registerSessionRoutes(mux *http.ServeMux) {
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
		permissions := trust.PermissionsForRole(s.Role)
		telegramBound := false
		displayName := ""
		if c.Auth.Accounts != nil {
			if acc, err := c.Auth.Accounts.FindByActor(r.Context(), s.ActorID); err == nil {
				telegramBound = acc.TelegramUserID > 0
				displayName = acc.DisplayName
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"actor_id":       s.ActorID,
			"name":           displayName,
			"role":           s.Role,
			"node_id":        s.NodeID,
			"cluster":        s.ClusterID,
			"permissions":    permissions,
			"grants":         grants,
			"telegram_bound": telegramBound,
		})
	})
	mux.HandleFunc("GET /api/v1/audit", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "audit:read") {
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
		if c.Admin != nil && after == 0 && len(entries) < 100 {
			if adminEvents, err := c.Admin.ListAudit(r.Context(), opID, 100-len(entries)); err == nil {
				for _, ev := range adminEvents {
					entries = append(entries, map[string]any{
						"id":           "admin-" + strconv.FormatInt(ev.Sequence, 10),
						"operation_id": ev.OperationID,
						"actor_id":     ev.ActorID,
						"action":       ev.Action,
						"target":       ev.Target,
						"result":       ev.Outcome,
						"at":           ev.At,
						"detail":       ev.Detail,
					})
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
	})
	mux.HandleFunc("GET /api/v1/membership", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "membership:read") {
			return
		}
		if c.Admin != nil {
			list, err := c.Admin.ListMemberships(r.Context())
			if err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "membership unavailable")
				return
			}
			if list == nil {
				list = []admin.MembershipView{}
			}
			writeJSON(w, http.StatusOK, map[string]any{"memberships": list, "stale": false})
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
		writeJSON(w, http.StatusOK, map[string]any{"memberships": memberships, "stale": false})
	})
	mux.HandleFunc("GET /api/v1/trust", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "trust:read") {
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
		writeJSON(w, http.StatusOK, resp)
	})
	mux.HandleFunc("GET /api/v1/grants", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "grant:read") {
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
		writeJSON(w, http.StatusOK, map[string]any{"grants": grants})
	})
	mux.HandleFunc("GET /api/v1/requests", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "request:read") {
			return
		}
		if c.Auth.Accounts == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "registrations unavailable")
			return
		}
		requests, err := c.Auth.listRequests(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "requests unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"requests": requests})
	})
	mux.HandleFunc("GET /api/v1/roles", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !c.requirePermission(w, r, s, "user:read", "role:assign") {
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
		accessByNode := map[string]string{}
		if c.Admin != nil {
			if metas, err := c.Admin.ListNodeMetadata(r.Context()); err == nil {
				for _, meta := range metas {
					accessByNode[meta.ID] = meta.Access
				}
			}
		}
		publicServerIDs := []string{}
		exclusiveServerIDs := []string{}
		for _, id := range serverIDs {
			switch accessByNode[id] {
			case "exclusive":
				exclusiveServerIDs = append(exclusiveServerIDs, id)
			case "admin":
			default:
				publicServerIDs = append(publicServerIDs, id)
			}
		}
		roles := []map[string]any{
			{"id": "admin", "name": "Admin", "description": "Администратор", "kind": "access", "servers": serverIDs, "limits": map[string]any{}, "assignable": true},
			{"id": "user", "name": "Пользователь", "description": "Web ЛК и TMA", "kind": "access", "servers": serverIDs, "limits": map[string]any{}, "assignable": true},
			{"id": "standard", "name": "Стандарт", "description": "6 ключей, общие серверы", "kind": "tariff", "servers": publicServerIDs, "limits": map[string]any{"keys": 6}, "assignable": false},
			{"id": "premium", "name": "Премиум", "description": "20 ключей, общие серверы", "kind": "tariff", "servers": publicServerIDs, "limits": map[string]any{"keys": 20}, "assignable": false},
			{"id": "exclusive", "name": "Эксклюзив", "description": "Назначенные серверы", "kind": "tariff", "servers": exclusiveServerIDs, "limits": map[string]any{"keys": 0}, "assignable": false},
			{"id": "test", "name": "Тест", "description": "1 профиль в каскаде, 7 дней", "kind": "tariff", "servers": publicServerIDs, "limits": map[string]any{"keys": 1}, "assignable": false},
		}
		accounts, err := c.Auth.listRoleAccounts(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "accounts unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"roles": roles, "servers": servers, "accounts": accounts, "stale": false})
	})
}
