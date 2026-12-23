package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

func TestRoleAssignOptimisticConcurrencyAndNoEscalation(t *testing.T) {
	f, reg, _ := newRegistrationFixture(t)
	ctx := context.Background()
	f.applyGrant(t, reg, "admin-1", "admin", "role:assign", "cluster", "g-role-assign")
	f.applyGrant(t, reg, "admin-1", "admin", "user:read", "*", "g-user-read")
	f.applyGrant(t, reg, "admin-1", "admin", "membership:read", "*", "g-membership-read")
	// Give locked-1 an admin read grant; after demotion it must stop working.
	f.applyGrant(t, reg, "locked-1", "admin", "membership:read", "*", "g-locked-membership")
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	_, lockedCookie, lockedCSRF := f.login("locked", "correct horse battery staple")
	if lockedCookie == nil || lockedCSRF == "" {
		t.Fatal("locked login failed")
	}
	// Admin read route works before demotion.
	if w := f.do(http.MethodGet, "/api/v1/membership", "", nil, lockedCookie); w.Code != http.StatusOK {
		t.Fatalf("locked membership before demotion: %d %s", w.Code, w.Body.String())
	}
	// Roles view includes accounts with versions and no secrets.
	rolesResp := f.do(http.MethodGet, "/api/v1/roles", "", nil, adminCookie)
	if rolesResp.Code != http.StatusOK {
		t.Fatalf("roles: %d %s", rolesResp.Code, rolesResp.Body.String())
	}
	var rolesView struct {
		Roles []struct {
			ID         string         `json:"id"`
			Kind       string         `json:"kind"`
			Assignable bool           `json:"assignable"`
			Limits     map[string]any `json:"limits"`
		} `json:"roles"`
		Accounts []roleAccountView `json:"accounts"`
	}
	if err := json.Unmarshal(rolesResp.Body.Bytes(), &rolesView); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rolesResp.Body.String(), "$argon2id$") || strings.Contains(rolesResp.Body.String(), "correct horse") {
		t.Fatal("roles view leaked secrets")
	}
	if len(rolesView.Accounts) < 2 {
		t.Fatalf("accounts missing: %+v", rolesView.Accounts)
	}
	assignable := map[string]bool{}
	rolesByID := map[string]struct {
		Kind   string
		Limits map[string]any
	}{}
	for _, role := range rolesView.Roles {
		assignable[role.ID] = role.Assignable
		rolesByID[role.ID] = struct {
			Kind   string
			Limits map[string]any
		}{role.Kind, role.Limits}
	}
	if !assignable["user"] || !assignable["admin"] {
		t.Fatalf("role matrix assignable flags: %+v", assignable)
	}
	for id, wantKeys := range map[string]float64{"standard": 6, "premium": 20, "exclusive": 0, "test": 1} {
		role, ok := rolesByID[id]
		if !ok || assignable[id] || role.Kind != "tariff" || role.Limits["keys"] != wantKeys {
			t.Fatalf("tariff role %s missing or invalid: %+v assignable=%v", id, role, assignable[id])
		}
	}
	if role, ok := rolesByID["admin"]; !ok || !assignable["admin"] || role.Kind != "access" || len(role.Limits) != 0 {
		t.Fatalf("admin access role missing or invalid: %+v assignable=%v", role, assignable["admin"])
	}
	var adminVersion, userVersion, lockedVersion uint64
	for _, acc := range rolesView.Accounts {
		switch acc.ActorID {
		case "admin-1":
			adminVersion = uint64(acc.Version)
		case "user-1":
			userVersion = uint64(acc.Version)
		case "locked-1":
			lockedVersion = uint64(acc.Version)
		}
	}
	if adminVersion == 0 || userVersion == 0 || lockedVersion == 0 {
		t.Fatalf("versions missing: %+v", rolesView.Accounts)
	}
	assign := func(op, target, role string, expected uint64, payloadExtra string, fresh bool) *httptestResponse {
		t.Helper()
		f.fresh = fresh
		g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-role-assign", ActorID: "admin-1", OwnerID: "cluster", ProfileID: "*", Action: "role:assign", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
		token, _ := trust.SignGrantV3(f.root, g)
		payload := `{"role":"` + role + `"` + payloadExtra + `}`
		cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: op, ActorID: "admin-1", GrantID: "g-role-assign", Action: "role:assign", OwnerID: "cluster", ProfileID: target, ExpectedVersion: expected}
		w := f.do(http.MethodPost, "/api/v1/session/commands", f.sessionCommandBody(t, token, cmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
		return &httptestResponse{w.Code, w.Body.String()}
	}
	// Stale trust and stale version are rejected without changing state.
	if w := assign("op-role-stale-trust", "user-1", "admin", userVersion, "", false); w.code != http.StatusForbidden || !strings.Contains(w.body, `"stale_trust"`) {
		t.Fatalf("stale trust role assign: %d %s", w.code, w.body)
	}
	if w := assign("op-role-stale-version", "user-1", "admin", userVersion+5, "", true); w.code != http.StatusConflict {
		t.Fatalf("stale version role assign: %d %s", w.code, w.body)
	}
	// Only user and admin are assignable.
	if w := assign("op-role-unknown", "user-1", "superadmin", userVersion, "", true); w.code != http.StatusBadRequest || !strings.Contains(w.body, `"invalid_role"`) {
		t.Fatalf("unknown role accepted: %d %s", w.code, w.body)
	}
	// Promote user-1 -> admin; old session is revoked and old role grants do not leak.
	_, oldUserCookie, _ := f.login("user", "correct horse battery staple")
	if oldUserCookie == nil {
		t.Fatal("user login failed")
	}
	if w := assign("op-role-promote", "user-1", "admin", userVersion, "", true); w.code != http.StatusAccepted || !strings.Contains(w.body, `"status":"Applied"`) || !strings.Contains(w.body, `"role":"admin"`) {
		t.Fatalf("promote: %d %s", w.code, w.body)
	}
	if w := f.do(http.MethodGet, "/api/v1/session", "", nil, oldUserCookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("old session survived role change: %d %s", w.Code, w.Body.String())
	}
	w, promotedCookie, _ := f.login("user", "correct horse battery staple")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"admin"`) {
		t.Fatalf("promoted login: %d %s", w.Code, w.Body.String())
	}
	sessionResp := f.do(http.MethodGet, "/api/v1/session", "", nil, promotedCookie)
	if sessionResp.Code != http.StatusOK || strings.Contains(sessionResp.Body.String(), "self:profile:create") {
		t.Fatalf("promoted session grants leaked old role grants: %d %s", sessionResp.Code, sessionResp.Body.String())
	}
	// Demote locked-1 -> user; old admin session revoked and old admin grant is not usable.
	if w := assign("op-role-demote", "locked-1", "user", lockedVersion, "", true); w.code != http.StatusAccepted {
		t.Fatalf("demote: %d %s", w.code, w.body)
	}
	if w := f.do(http.MethodGet, "/api/v1/membership", "", nil, lockedCookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("demoted old session survived: %d %s", w.Code, w.Body.String())
	}
	w, demotedCookie, _ := f.login("locked", "correct horse battery staple")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"user"`) {
		t.Fatalf("demoted login: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/membership", "", nil, demotedCookie); w.Code != http.StatusForbidden {
		t.Fatalf("demoted user retained admin read grant: %d %s", w.Code, w.Body.String())
	}
	// Self role change is forbidden; re-assign with the stale version conflicts.
	if w := assign("op-role-self", "admin-1", "user", adminVersion, "", true); w.code != http.StatusForbidden || !strings.Contains(w.body, `"self_role_change_forbidden"`) {
		t.Fatalf("self role change: %d %s", w.code, w.body)
	}
	if w := assign("op-role-stale-after", "user-1", "user", userVersion, "", true); w.code != http.StatusConflict {
		t.Fatalf("stale version after promote: %d %s", w.code, w.body)
	}
	// Role assignment is audited without secrets.
	audit, err := f.store.Audit(ctx, 0, 100)
	if err != nil || len(audit) == 0 {
		t.Fatalf("audit: %v", err)
	}
	rawAudit, _ := json.Marshal(audit)
	if !strings.Contains(string(rawAudit), "role_assign") {
		t.Fatal("role assignment missing from audit")
	}
	for _, secret := range []string{"correct horse", "$argon2id$", adminCookie.Value, adminCSRF, lockedCSRF} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("secret leaked into audit: %s", secret)
		}
	}
}

type httptestResponse struct {
	code int
	body string
}

type roleAccountView struct {
	ActorID        string `json:"actor_id"`
	Login          string `json:"login"`
	Name           string `json:"name"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	Version        int64  `json:"version"`
	SelfRegistered bool   `json:"self_registered"`
}

var _ = session.CookieName
var _ = time.Second
