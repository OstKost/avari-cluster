package httpapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type registrationRegistry struct {
	f   *authFixture
	reg *trust.SignedRegistry
}

func (r registrationRegistry) GrantActive(ctx context.Context, cluster, id, token string) (bool, error) {
	return r.reg.GrantActive(ctx, cluster, id, token)
}
func (r registrationRegistry) CheckCritical(ctx context.Context, cluster, id, token string) error {
	if !r.f.fresh {
		return trust.ErrStale
	}
	ok, err := r.reg.GrantActive(ctx, cluster, id, token)
	if err != nil {
		return err
	}
	if !ok {
		return trust.ErrUnauthorized
	}
	return nil
}
func (r registrationRegistry) ListGrantV3(ctx context.Context, actorID, role string) ([]trust.GrantV3Record, error) {
	return r.reg.ListGrantV3(ctx, actorID, role)
}
func (r registrationRegistry) ListNodes(ctx context.Context) ([]trust.NodeRecord, error) {
	return r.reg.ListNodes(ctx)
}
func (r registrationRegistry) HasActiveGrant(ctx context.Context, actorID, action string, now time.Time) (bool, error) {
	return r.reg.HasActiveGrant(ctx, actorID, action, now)
}
func (r registrationRegistry) HasActiveGrantForRole(ctx context.Context, actorID, role, action string, now time.Time) (bool, error) {
	return r.reg.HasActiveGrantForRole(ctx, actorID, role, action, now)
}

type registrationExporter struct{}

func (registrationExporter) Export(context.Context, profiles.Profile) ([]byte, error) {
	return []byte("synthetic-config"), nil
}

func newRegistrationFixture(t *testing.T) (*authFixture, *trust.SignedRegistry, registrationRegistry) {
	t.Helper()
	f := newAuthFixture(t)
	rootPub := ed25519.PublicKey(f.root.Public().(ed25519.PublicKey))
	reg, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	wrapper := registrationRegistry{f: f, reg: reg}
	f.auth.Registry = reg
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, Registry: wrapper, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	httpapi.RegisterExport(f.mux, "node-a", f.storage, nil, registrationExporter{}, f.auth)
	return f, reg, wrapper
}

func (f *authFixture) applyGrant(t *testing.T, reg *trust.SignedRegistry, actorID, role, action, ownerID, grantID string) string {
	t.Helper()
	g := trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: grantID, ActorID: actorID,
		OwnerID: ownerID, ProfileID: "*", Action: action, Role: role,
		NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix(),
	}
	token, err := trust.SignGrantV3(f.root, g)
	if err != nil {
		t.Fatal(err)
	}
	event, err := trust.SignGrantEvent(f.root, "lab", grantID, 1, "issue", token)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.ApplyGrantEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	return token
}

func (f *authFixture) sessionCommandBody(t *testing.T, token string, cmd trust.SessionCommand, payload string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(payload))
	cmd.PayloadSHA256 = hex.EncodeToString(sum[:])
	raw, err := json.Marshal(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *authFixture) register(t *testing.T, login, password, name string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"login": login, "password": password, "name": name})
	return f.do(http.MethodPost, "/api/v1/auth/register", string(body), map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
}

func (f *authFixture) listRequests(t *testing.T, cookie *http.Cookie) []map[string]any {
	t.Helper()
	w := f.do(http.MethodGet, "/api/v1/requests", "", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("list requests: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Requests []map[string]any `json:"requests"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Requests
}

func TestRegistrationApprovalFlowCreatesActiveUserWithBaselineGrants(t *testing.T) {
	f, reg, _ := newRegistrationFixture(t)
	ctx := context.Background()
	const userLogin = "new.user@lab.invalid"
	const userPassword = "new user strong pass 2026"
	if w := f.register(t, userLogin, userPassword, "New User"); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Pending"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}
	// Pending login is forbidden with a clear code and no session.
	w, cookie, _ := f.login(userLogin, userPassword)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"registration_pending"`) || cookie != nil || len(w.Result().Cookies()) != 0 {
		t.Fatalf("pending login: %d %s cookies=%v", w.Code, w.Body.String(), w.Result().Cookies())
	}
	// Duplicate registration does not create a second account and is generic.
	if w := f.register(t, userLogin, "another strong pass 2026", "Duplicate"); w.Code != http.StatusAccepted {
		t.Fatalf("duplicate register: %d %s", w.Code, w.Body.String())
	}
	// Admin login; admin role may list requests without a per-action grant.
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	requests := f.listRequests(t, adminCookie)
	if len(requests) != 1 || requests[0]["username"] != userLogin || requests[0]["status"] != "New" || requests[0]["kind"] != "registration" || requests[0]["requested_role"] != "user" {
		t.Fatalf("requests: %+v", requests)
	}
	requestID, _ := requests[0]["id"].(string)
	if requestID == "" || strings.Contains(mustJSON(t, requests), "argon2") || strings.Contains(mustJSON(t, requests), userPassword) {
		t.Fatalf("request leaked secrets or missing id: %+v", requests)
	}
	// Decision requires request:decide and fresh trust.
	f.applyGrant(t, reg, "admin-1", "admin", "request:decide", "cluster", "g-request-decide")
	decide := func(op, requestID, payload string, fresh bool) *httptest.ResponseRecorder {
		f.fresh = fresh
		cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: op, ActorID: "admin-1", GrantID: "g-request-decide", Action: "request:decide", OwnerID: "cluster", ProfileID: requestID, ExpectedVersion: 0}
		body := f.sessionCommandBody(t, "token-not-needed", cmd, payload)
		// Use the real grant token by replacing the placeholder in the body.
		var raw map[string]any
		_ = json.Unmarshal([]byte(body), &raw)
		g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-request-decide", ActorID: "admin-1", OwnerID: "cluster", ProfileID: "*", Action: "request:decide", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
		token, _ := trust.SignGrantV3(f.root, g)
		raw["grant"] = token
		rawBytes, _ := json.Marshal(raw)
		return f.do(http.MethodPost, "/api/v1/session/commands", string(rawBytes), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
	}
	if w := decide("op-stale", requestID, `{"decision":"approve"}`, false); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale approval: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-approve", requestID, `{"decision":"approve"}`, true); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Applied"`) {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	requests = f.listRequests(t, adminCookie)
	if len(requests) != 1 || requests[0]["status"] != "Approved" || requests[0]["decided_by"] != "admin-1" {
		t.Fatalf("approved requests: %+v", requests)
	}
	// Approved user can log in and receives role permissions without per-action grants.
	w, userCookie, userCSRF := f.login(userLogin, userPassword)
	if w.Code != http.StatusOK || userCookie == nil || !strings.Contains(w.Body.String(), `"role":"user"`) {
		t.Fatalf("approved login: %d %s", w.Code, w.Body.String())
	}
	sessionResp := f.do(http.MethodGet, "/api/v1/session", "", nil, userCookie)
	if sessionResp.Code != http.StatusOK {
		t.Fatalf("session: %d %s", sessionResp.Code, sessionResp.Body.String())
	}
	var session struct {
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal(sessionResp.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	permissions := map[string]bool{}
	for _, action := range session.Permissions {
		permissions[action] = true
	}
	for _, action := range []string{"self:profile:read", "self:profile:create", "self:profile:export", "self:limit:read", "self:balance:read", "self:billing:pay", "self:billing:snooze"} {
		if !permissions[action] {
			t.Fatalf("missing role permission %s in %+v", action, session.Permissions)
		}
	}
	availabilityResp := f.do(http.MethodGet, "/api/v1/self/availability", "", nil, userCookie)
	if availabilityResp.Code != http.StatusOK {
		t.Fatalf("self availability: %d %s", availabilityResp.Code, availabilityResp.Body.String())
	}
	var availability struct {
		Servers []struct {
			Protocols []string `json:"protocols"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(availabilityResp.Body.Bytes(), &availability); err != nil || len(availability.Servers) == 0 || len(availability.Servers[0].Protocols) == 0 {
		t.Fatalf("self availability missing protocols: %s", availabilityResp.Body.String())
	}
	// Self profile create and export are authorized by the user role.
	createPayload := `{"name":"My key","protocol":"Hysteria 2","route":"Direct","owner_id":"node-a","profile_id":"p-self-1"}`
	createCmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-self-1", ActorID: mustActorID(t, f, userLogin), Role: "user", Action: "self:profile:create", OwnerID: "node-a", ProfileID: "p-self-1", ExpectedVersion: 0}
	createSum := sha256.Sum256([]byte(createPayload))
	createCmd.PayloadSHA256 = hex.EncodeToString(createSum[:])
	createBodyRaw, _ := json.Marshal(map[string]any{"command": createCmd, "payload": json.RawMessage(createPayload)})
	createBody := string(createBodyRaw)
	if w := f.do(http.MethodPost, "/api/v1/session/commands", createBody, map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie); w.Code != http.StatusAccepted {
		t.Fatalf("self create: %d %s", w.Code, w.Body.String())
	}
	decision, err := f.storage.Decide(ctx, "node-a", "op-self-1")
	if err != nil || decision.Profile == nil || decision.Profile.Protocol != "hy2" {
		t.Fatalf("decide self profile: %+v %v", decision, err)
	}
	if userID, err := f.storage.ProfileUserID(ctx, "p-self-1"); err != nil || userID == "" {
		t.Fatalf("self profile user metadata: %q %v", userID, err)
	}
	if err := f.storage.ConfirmRuntime(ctx, "op-self-1", *decision.Profile); err != nil {
		t.Fatal(err)
	}
	if w := f.do(http.MethodGet, "/api/v1/self/profiles", "", nil, userCookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"p-self-1"`) {
		t.Fatalf("self profiles: %d %s", w.Code, w.Body.String())
	}
	challengeResp := f.do(http.MethodPost, "/api/v1/profiles/p-self-1/config/challenge", "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": userCSRF, "X-Avari-Owner": "node-a"}, userCookie)
	if challengeResp.Code != http.StatusOK {
		t.Fatalf("export challenge: %d %s", challengeResp.Code, challengeResp.Body.String())
	}
	var challenge struct{ Nonce string }
	if err := json.Unmarshal(challengeResp.Body.Bytes(), &challenge); err != nil || challenge.Nonce == "" {
		t.Fatalf("challenge body: %s %v", challengeResp.Body.String(), err)
	}
	exportResp := f.do(http.MethodGet, "/api/v1/profiles/p-self-1/config", "", map[string]string{"X-Avari-Owner": "node-a", "X-Avari-Challenge": challenge.Nonce}, userCookie)
	if exportResp.Code != http.StatusOK || exportResp.Body.String() != "synthetic-config" {
		t.Fatalf("self export: %d %s", exportResp.Code, exportResp.Body.String())
	}
	// Audit must not contain passwords, hashes, tokens or CSRF values.
	audit, err := f.store.Audit(ctx, 0, 100)
	if err != nil || len(audit) == 0 {
		t.Fatalf("audit: %v", err)
	}
	rawAudit, _ := json.Marshal(audit)
	for _, secret := range []string{userPassword, "another strong pass", "$argon2id$", userCookie.Value, userCSRF, adminCookie.Value, adminCSRF} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("secret leaked into auth audit: %s", secret)
		}
	}
}

func TestRegistrationRejectWeakDuplicateRateLimitAndRoleGuard(t *testing.T) {
	f, reg, _ := newRegistrationFixture(t)
	ctx := context.Background()
	// Weak password is rejected without creating a request.
	if w := f.register(t, "weak@lab.invalid", "short", "Weak"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"weak_password"`) {
		t.Fatalf("weak register: %d %s", w.Code, w.Body.String())
	}
	// Rate limit after repeated failures for the same login/IP.
	for i := 0; i < 5; i++ {
		w := f.register(t, "rate@lab.invalid", "short", "Rate")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("rate weak %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if w := f.register(t, "rate@lab.invalid", "strong enough pass 2026", "Rate"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit not enforced: %d %s", w.Code, w.Body.String())
	}
	// Register two users: one rejected, one approved with role guard.
	if w := f.register(t, "reject@lab.invalid", "reject strong pass 2026", "Reject Me"); w.Code != http.StatusAccepted {
		t.Fatalf("register reject: %d %s", w.Code, w.Body.String())
	}
	if w := f.register(t, "guard@lab.invalid", "guard strong pass 2026", "Guard"); w.Code != http.StatusAccepted {
		t.Fatalf("register guard: %d %s", w.Code, w.Body.String())
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	f.applyGrant(t, reg, "admin-1", "admin", "request:decide", "cluster", "g-request-decide")
	requests := f.listRequests(t, adminCookie)
	ids := map[string]string{}
	for _, item := range requests {
		ids[item["username"].(string)] = item["id"].(string)
	}
	decide := func(op, requestID, payload string) *httptest.ResponseRecorder {
		f.fresh = true
		g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-request-decide", ActorID: "admin-1", OwnerID: "cluster", ProfileID: "*", Action: "request:decide", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
		token, _ := trust.SignGrantV3(f.root, g)
		cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: op, ActorID: "admin-1", GrantID: "g-request-decide", Action: "request:decide", OwnerID: "cluster", ProfileID: requestID, ExpectedVersion: 0}
		return f.do(http.MethodPost, "/api/v1/session/commands", f.sessionCommandBody(t, token, cmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
	}
	if w := decide("op-reject", ids["reject@lab.invalid"], `{"decision":"reject","reason":"synthetic reject"}`); w.Code != http.StatusAccepted {
		t.Fatalf("reject: %d %s", w.Code, w.Body.String())
	}
	w, cookie, _ := f.login("reject@lab.invalid", "reject strong pass 2026")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"registration_rejected"`) || cookie != nil {
		t.Fatalf("rejected login: %d %s", w.Code, w.Body.String())
	}
	// Reject requires reason; approve cannot assign admin role.
	if w := decide("op-reject-empty", ids["guard@lab.invalid"], `{"decision":"reject"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("reject without reason: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-approve-admin", ids["guard@lab.invalid"], `{"decision":"approve","role":"admin"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("approve admin role: %d %s", w.Code, w.Body.String())
	}
	requests = f.listRequests(t, adminCookie)
	for _, item := range requests {
		if item["username"] == "reject@lab.invalid" && (item["status"] != "Rejected" || item["reason"] != "synthetic reject") {
			t.Fatalf("rejected request view: %+v", item)
		}
	}
	audit, err := f.store.Audit(ctx, 0, 100)
	if err != nil || len(audit) == 0 {
		t.Fatalf("audit: %v", err)
	}
	rawAudit, _ := json.Marshal(audit)
	for _, secret := range []string{"short", "reject strong pass", "guard strong pass", "$argon2id$"} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("secret leaked into audit: %s", secret)
		}
	}
}

func TestPasswordResetApprovalRejectPolicyAndSessionRevocation(t *testing.T) {
	f, _, _ := newRegistrationFixture(t)
	ctx := context.Background()
	// A user logs in before requesting a reset; approval must revoke this session.
	_, oldCookie, _ := f.login("user", "correct horse battery staple")
	if oldCookie == nil {
		t.Fatal("user login failed")
	}
	reset := func(login, password string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"login": login, "password": password})
		return f.do(http.MethodPost, "/api/v1/auth/password/reset", string(body), map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	}
	if w := reset("user", "short"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"weak_password"`) || !strings.Contains(w.Body.String(), "6-256") {
		t.Fatalf("weak reset: %d %s", w.Code, w.Body.String())
	}
	if w := reset("user", "abcdef"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"weak_password"`) {
		t.Fatalf("letter-only reset: %d %s", w.Code, w.Body.String())
	}
	// Unknown and inactive accounts receive the same generic Pending response and create no request.
	if w := reset("missing", "newpass1"); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Pending"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("unknown reset: %d %s", w.Code, w.Body.String())
	}
	if err := f.store.CreatePending(ctx, accounts.Account{ActorID: "reg-pending", Login: "pending.user", PasswordHash: "x", Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if w := reset("pending.user", "newpass1"); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Pending"`) {
		t.Fatalf("inactive reset: %d %s", w.Code, w.Body.String())
	}
	if w := reset("user", "newpass1"); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Pending"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("reset request: %d %s", w.Code, w.Body.String())
	}
	// The old password stays valid until admin approval.
	if w, _, _ := f.login("user", "correct horse battery staple"); w.Code != http.StatusOK {
		t.Fatalf("old password stopped before approval: %d %s", w.Code, w.Body.String())
	}
	// Non-admin cannot list or decide requests.
	if w := f.do(http.MethodGet, "/api/v1/requests", "", nil, oldCookie); w.Code != http.StatusForbidden {
		t.Fatalf("user listed requests: %d %s", w.Code, w.Body.String())
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	requests := f.listRequests(t, adminCookie)
	var resetID string
	for _, item := range requests {
		if item["kind"] == "password_reset" {
			if resetID != "" {
				t.Fatalf("unexpected reset requests: %+v", requests)
			}
			resetID, _ = item["id"].(string)
			if item["username"] != "user" || item["status"] != "New" || item["requested_role"] != nil {
				t.Fatalf("reset request view: %+v", item)
			}
		}
	}
	if resetID == "" || strings.Contains(mustJSON(t, requests), "argon2") || strings.Contains(mustJSON(t, requests), "newpass1") {
		t.Fatalf("reset request missing or leaked secrets: %+v", requests)
	}
	decide := func(op, id, payload string, fresh bool) *httptest.ResponseRecorder {
		f.fresh = fresh
		cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: op, ActorID: "admin-1", Role: "admin", Action: "request:decide", OwnerID: "cluster", ProfileID: id, ExpectedVersion: 0}
		return f.do(http.MethodPost, "/api/v1/session/commands", f.sessionCommandBody(t, "", cmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
	}
	if w := decide("op-reset-stale", resetID, `{"decision":"approve"}`, false); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale reset approve: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-reset-role", resetID, `{"decision":"approve","role":"user"}`, true); w.Code != http.StatusBadRequest {
		t.Fatalf("reset approval with role: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-reset-reject-empty", resetID, `{"decision":"reject"}`, true); w.Code != http.StatusBadRequest {
		t.Fatalf("reset reject without reason: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-reset-approve", resetID, `{"decision":"approve"}`, true); w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"Applied"`) {
		t.Fatalf("approve reset: %d %s", w.Code, w.Body.String())
	}
	// Approval revokes existing sessions, invalidates the old password and activates the new one.
	if w := f.do(http.MethodGet, "/api/v1/session", "", nil, oldCookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("old session survived reset: %d %s", w.Code, w.Body.String())
	}
	if w, _, _ := f.login("user", "correct horse battery staple"); w.Code != http.StatusUnauthorized {
		t.Fatalf("old password survived reset: %d %s", w.Code, w.Body.String())
	}
	if w, _, _ := f.login("user", "newpass1"); w.Code != http.StatusOK {
		t.Fatalf("new password rejected: %d %s", w.Code, w.Body.String())
	}
	requests = f.listRequests(t, adminCookie)
	for _, item := range requests {
		if item["id"] == resetID && (item["status"] != "Approved" || item["decided_by"] != "admin-1") {
			t.Fatalf("approved reset view: %+v", item)
		}
	}
	if w := decide("op-reset-approve-again", resetID, `{"decision":"approve"}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("idempotent reset approve: %d %s", w.Code, w.Body.String())
	}
	if w := decide("op-reset-opposite", resetID, `{"decision":"reject","reason":"late"}`, true); w.Code != http.StatusConflict {
		t.Fatalf("opposite reset decision: %d %s", w.Code, w.Body.String())
	}
	// Rejection keeps the current password (newpass1) and requires a reason.
	if w := reset("user", "rejectpass2"); w.Code != http.StatusAccepted {
		t.Fatalf("second reset request: %d %s", w.Code, w.Body.String())
	}
	requests = f.listRequests(t, adminCookie)
	var rejectID string
	for _, item := range requests {
		if item["kind"] == "password_reset" && item["status"] == "New" {
			rejectID, _ = item["id"].(string)
		}
	}
	if rejectID == "" {
		t.Fatalf("second reset request missing: %+v", requests)
	}
	if w := decide("op-reset-reject", rejectID, `{"decision":"reject","reason":"synthetic reject"}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("reject reset: %d %s", w.Code, w.Body.String())
	}
	if w, _, _ := f.login("user", "rejectpass2"); w.Code != http.StatusUnauthorized {
		t.Fatalf("rejected password activated: %d %s", w.Code, w.Body.String())
	}
	if w, _, _ := f.login("user", "newpass1"); w.Code != http.StatusOK {
		t.Fatalf("rejected reset changed current password: %d %s", w.Code, w.Body.String())
	}
	stored, err := f.store.FindPasswordReset(ctx, rejectID)
	if err != nil || stored.PasswordHash != "" || stored.Status != accounts.PasswordResetRejected || stored.DecisionReason != "synthetic reject" {
		t.Fatalf("rejected reset storage: %+v %v", stored, err)
	}
	// Audit and request views never contain passwords or hashes.
	audit, err := f.store.Audit(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	rawAudit, _ := json.Marshal(audit)
	for _, secret := range []string{"newpass1", "rejectpass2", "$argon2id$"} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("secret leaked into reset audit: %s", secret)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func mustActorID(t *testing.T, f *authFixture, login string) string {
	t.Helper()
	acc, err := f.store.FindByLogin(context.Background(), login)
	if err != nil {
		t.Fatal(err)
	}
	return acc.ActorID
}
