package httpapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

type httpTestRegistry struct {
	*trust.SignedRegistry
	active map[string]bool
}

func (r *httpTestRegistry) HasActiveGrant(_ context.Context, actorID, action string, _ time.Time) (bool, error) {
	return r.active[actorID+"|"+action], nil
}

func (r *httpTestRegistry) HasActiveGrantForRole(_ context.Context, actorID, _ string, action string, _ time.Time) (bool, error) {
	return r.active[actorID+"|"+action], nil
}

type httpTestCascadeGate struct {
	applied    []cascade.Config
	obs        *cascade.Observation
	observeErr error
}

func (g *httpTestCascadeGate) ApplyCascade(_ context.Context, cfg cascade.Config) error {
	g.applied = append(g.applied, cfg)
	active := cfg.ManualExit
	if active == "" {
		for _, ex := range cfg.Exits {
			if ex.Enabled {
				active = ex.ID
				break
			}
		}
	}
	status := "active"
	if active == "" {
		status = "unavailable"
	}
	g.obs = &cascade.Observation{CascadeID: cfg.CascadeID, Version: cfg.Version, PolicyVersion: cfg.PolicyVersion, ActiveExit: active, Status: status, OperationID: cfg.OperationID}
	return nil
}

func (g *httpTestCascadeGate) ObserveCascade(context.Context, string) (*cascade.Observation, error) {
	if g.observeErr != nil {
		return nil, g.observeErr
	}
	return g.obs, nil
}

func httpSignArray(t *testing.T, key ed25519.PrivateKey, typ string, fields []any) string {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func newAdminHTTPFixture(t *testing.T) (*authFixture, *admin.Store, *trust.SignedRegistry, *trust.Freshness, *httpTestCascadeGate, *httpTestRegistry) {
	t.Helper()
	f := newAuthFixture(t)
	pub := f.root.Public().(ed25519.PublicKey)
	reg, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", pub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	tlsPub, _, _ := ed25519.GenerateKey(rand.Reader)
	spki, _ := x509.MarshalPKIXPublicKey(tlsPub)
	resultPub, _, _ := ed25519.GenerateKey(rand.Reader)
	enroll := httpSignArray(t, f.root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "node-a", uint64(1), "enroll", spki, []byte(resultPub)})
	if err := reg.ApplyMembership(context.Background(), enroll); err != nil {
		t.Fatal(err)
	}
	store, err := admin.Open(filepath.Join(t.TempDir(), "admin.db"), "lab", "node-a", pub, func() time.Time { return f.now }, reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	fresh, err := trust.NewFreshness(reg, "node-a", 5*time.Minute, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	gate := &httpTestCascadeGate{}
	store.SetFreshness(fresh)
	store.SetCascadeGate(gate)
	f.auth.Admin = store
	f.auth.Profiles = f.storage
	f.auth.VerifyGrant = func(ctx context.Context, token string, cmd trust.SessionCommand, role string) error {
		g, err := trust.ParseGrantV3(token, pub, "lab")
		if err != nil {
			return trust.ErrUnauthorized
		}
		if g.GrantID != cmd.GrantID || g.ActorID != cmd.ActorID || g.Action != cmd.Action ||
			f.active[g.GrantID] != token || f.now.Unix() < g.NotBefore || f.now.Unix() >= g.NotAfter {
			return trust.ErrUnauthorized
		}
		if g.Role != role {
			return trust.ErrUnauthorized
		}
		if g.OwnerID != "" && g.OwnerID != "*" && g.OwnerID != cmd.OwnerID {
			return trust.ErrUnauthorized
		}
		if g.ProfileID != "" && g.ProfileID != "*" && g.ProfileID != cmd.ProfileID {
			return trust.ErrUnauthorized
		}
		if trust.IsCriticalGrantAction(cmd.Action) && !f.fresh {
			return trust.ErrStale
		}
		return nil
	}
	registry := &httpTestRegistry{SignedRegistry: reg, active: map[string]bool{}}
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, Registry: registry, Freshness: fresh, NodeID: "node-a", ClusterID: "lab", Admin: store, Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	f.mux.HandleFunc("GET /api/v1/operations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := f.auth.RequestSession(r); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		op, err := store.Operation(r.Context(), r.PathValue("id"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"operation_id": op.OperationID, "status": op.Status, "result": op.Result})
	})
	return f, store, reg, fresh, gate, registry
}

func safeGrantID(raw string) string {
	return strings.NewReplacer(":", "-", "/", "-", " ", "-").Replace(raw)
}

func (f *authFixture) adminGrant(t *testing.T, actorID, role, action, grantID string) string {
	t.Helper()
	grantID = safeGrantID(grantID)
	token, err := trust.SignGrantV3(f.root, trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: grantID, ActorID: actorID, OwnerID: "*", ProfileID: "*",
		Action: action, Role: role, NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.active[grantID] = token
	return token
}

func (f *authFixture) adminCommand(t *testing.T, cookie *http.Cookie, csrf, actorID, role, action, owner, target, opID string, expected uint64, payload string, fresh bool) *httptest.ResponseRecorder {
	t.Helper()
	grantID := safeGrantID("g-" + action + "-" + opID)
	token := f.adminGrant(t, actorID, role, action, grantID)
	sum := sha256.Sum256([]byte(payload))
	cmd := trust.SessionCommand{
		V: "avari-session-command-v1", Cluster: "lab", OperationID: opID, ActorID: actorID,
		GrantID: grantID, Action: action, OwnerID: owner, ProfileID: target,
		ExpectedVersion: expected, PayloadSHA256: hex.EncodeToString(sum[:]),
	}
	raw, _ := json.Marshal(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)})
	f.fresh = fresh
	return f.do(http.MethodPost, "/api/v1/session/commands", string(raw), map[string]string{
		"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf,
	}, cookie)
}

func pollOperation(t *testing.T, f *authFixture, cookie *http.Cookie, opID string) (int, map[string]any) {
	t.Helper()
	w := f.do(http.MethodGet, "/api/v1/operations/"+opID, "", nil, cookie)
	if w.Code != http.StatusOK && w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("poll %s: %d %s", opID, w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return w.Code, body
}

func TestAdminSessionMutationsEndToEnd(t *testing.T) {
	f, store, reg, fresh, gate, registry := newAdminHTTPFixture(t)
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	ctx := context.Background()
	// Read grant checks are enforced.
	if w := f.do(http.MethodGet, "/api/v1/limits", "", nil, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("limits without grant: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/limits", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("limits without session: %d", w.Code)
	}
	registry.active["admin-1|membership:read"] = true
	registry.active["admin-1|trust:read"] = true
	registry.active["admin-1|grant:read"] = true
	registry.active["admin-1|node:read"] = true
	registry.active["admin-1|cascade:read"] = true
	registry.active["admin-1|limit:read"] = true
	registry.active["admin-1|audit:read"] = true

	// Stale trust rejects critical admin mutations without state change.
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "membership:write", "cluster", "admin-2", "op-stale", 0, `{"subject":"admin-2","role":"web-admin","status":"Pending"}`, false); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale admin mutation: %d %s", w.Code, w.Body.String())
	}
	if _, err := store.Operation(ctx, "op-stale"); err == nil {
		t.Fatal("stale admin mutation persisted")
	}
	// Untrusted origin and invalid CSRF are denied.
	payload := `{"subject":"admin-2","role":"web-admin","status":"Pending","note":"synthetic"}`
	sum := sha256.Sum256([]byte(payload))
	token := f.adminGrant(t, "admin-1", "web-admin", "membership:write", "g-bad-origin")
	cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-bad-origin", ActorID: "admin-1", GrantID: "g-bad-origin", Action: "membership:write", OwnerID: "cluster", ProfileID: "-", ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(sum[:])}
	raw, _ := json.Marshal(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)})
	f.fresh = true
	if w := f.do(http.MethodPost, "/api/v1/session/commands", string(raw), map[string]string{"Content-Type": "application/json", "Origin": "https://evil.test", "X-Avari-CSRF": csrf}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("untrusted origin: %d", w.Code)
	}
	if w := f.do(http.MethodPost, "/api/v1/session/commands", string(raw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": "bad"}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("bad csrf: %d", w.Code)
	}

	// Membership write -> pending authority handoff -> signed apply -> read/audit.
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "membership:write", "cluster", "admin-2", "op-membership", 0, payload, true); w.Code != http.StatusAccepted || w.Header().Get("Location") != "/api/v1/operations/op-membership" {
		t.Fatalf("membership command: %d %s", w.Code, w.Body.String())
	}
	code, op := pollOperation(t, f, cookie, "op-membership")
	if code != http.StatusOK || op["status"] != "AcceptedLocally" {
		t.Fatalf("pending membership op: %d %+v", code, op)
	}
	result, _ := op["result"].(map[string]any)
	pending, _ := result["pending_authority"].(map[string]any)
	sp, _ := pending["signing_payload"].(map[string]any)
	if pending == nil || sp["subject"] != "admin-2" || sp["version"].(float64) != 1 {
		t.Fatalf("membership handoff: %+v", op)
	}
	ev := admin.MembershipEvent{Typ: admin.MembershipEventType, Cluster: "lab", OperationID: "op-membership", ActorID: "admin-1", Subject: "admin-2", Version: 1, Role: "web-admin", Status: "Pending", Note: "synthetic", IssuedAt: f.now.Unix(), Expires: f.now.Add(10 * time.Minute).Unix()}
	evToken, err := admin.SignMembershipEvent(f.root, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAuthorityEvent(ctx, evToken); err != nil {
		t.Fatal(err)
	}
	_, op = pollOperation(t, f, cookie, "op-membership")
	if op["status"] != "Applied" {
		t.Fatalf("membership not applied: %+v", op)
	}
	w := f.do(http.MethodGet, "/api/v1/membership", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"subject":"admin-2"`) || !strings.Contains(w.Body.String(), `"role":"web-admin"`) || !strings.Contains(w.Body.String(), `"version":1`) {
		t.Fatalf("membership read: %d %s", w.Code, w.Body.String())
	}
	// Audit endpoint combines admin audit; no secrets.
	w = f.do(http.MethodGet, "/api/v1/audit?operation_id=op-membership", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"entries"`) || !strings.Contains(w.Body.String(), `"membership:write"`) {
		t.Fatalf("admin audit: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "PRIVATE KEY") || strings.Contains(w.Body.String(), evToken) {
		t.Fatalf("secret in audit: %s", w.Body.String())
	}
	// Node write with signed metadata event.
	nodePayload := `{"id":"node-c","role":"Entry","address":"entry-c.lab.invalid:443","access":"public","protocols":["awg","Hysteria 2"],"task-action":"node:write"}`
	// Strict unknown field must be rejected.
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "node:write", "cluster", "node-c", "op-node-bad", 0, nodePayload, true); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown node field: %d %s", w.Code, w.Body.String())
	}
	nodePayload = `{"id":"node-c","role":"Entry","address":"entry-c.lab.invalid:443","access":"public","protocols":["awg","Hysteria 2"]}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "node:write", "cluster", "node-c", "op-node", 0, nodePayload, true); w.Code != http.StatusAccepted {
		t.Fatalf("node command: %d %s", w.Code, w.Body.String())
	}
	nodeEv := admin.NodeEvent{Typ: admin.NodeEventType, Cluster: "lab", OperationID: "op-node", ActorID: "admin-1", NodeID: "node-c", Version: 1, Role: "Entry", Address: "entry-c.lab.invalid:443", Access: "public", Protocols: []string{"AmneziaWG", "Hysteria 2"}, IssuedAt: f.now.Unix(), Expires: f.now.Add(10 * time.Minute).Unix()}
	nodeToken, err := admin.SignNodeEvent(f.root, nodeEv)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAuthorityEvent(ctx, nodeToken); err != nil {
		t.Fatal(err)
	}
	w = f.do(http.MethodGet, "/api/v1/nodes", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"node-c"`) || !strings.Contains(w.Body.String(), `"role":"Entry"`) || !strings.Contains(w.Body.String(), `"address":"entry-c.lab.invalid:443"`) || !strings.Contains(w.Body.String(), `"version":1`) || !strings.Contains(w.Body.String(), `"status":"Applied"`) {
		t.Fatalf("nodes read: %d %s", w.Code, w.Body.String())
	}

	// Grant issue pending -> signed grant event -> visible -> revoke pending -> signed revoke.
	grantPayload := `{"actor_id":"admin-2","action":"membership:read","role":"web-admin"}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "grant:issue", "cluster", "-", "op-grant-issue", 0, grantPayload, true); w.Code != http.StatusAccepted {
		t.Fatalf("grant issue: %d %s", w.Code, w.Body.String())
	}
	_, grantOp := pollOperation(t, f, cookie, "op-grant-issue")
	gresult, _ := grantOp["result"].(map[string]any)
	gpending, _ := gresult["pending_authority"].(map[string]any)
	greq, _ := gpending["signing_request"].(map[string]any)
	grantID, _ := greq["grant_id"].(string)
	if grantID == "" {
		t.Fatalf("grant handoff: %+v", grantOp)
	}
	grantToken, err := trust.SignGrantV3(f.root, trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: grantID, ActorID: "admin-2", OwnerID: "*", ProfileID: "*", Action: "membership:read", Role: "web-admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: int64(greq["not_after"].(float64))})
	if err != nil {
		t.Fatal(err)
	}
	grantEvent := httpSignArray(t, f.root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", grantID, uint64(1), "issue", grantToken})
	if err := store.ApplyAuthorityEvent(ctx, grantEvent); err != nil {
		t.Fatal(err)
	}
	_, grantOp = pollOperation(t, f, cookie, "op-grant-issue")
	if grantOp["status"] != "Applied" {
		t.Fatalf("grant not applied: %+v", grantOp)
	}
	active, err := reg.GrantActive(ctx, "lab", grantID, grantToken)
	if err != nil || !active {
		t.Fatalf("grant active=%v err=%v", active, err)
	}
	w = f.do(http.MethodGet, "/api/v1/grants", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"grant_id":"`+grantID+`"`) {
		t.Fatalf("grants read: %d %s", w.Code, w.Body.String())
	}
	revokePayload := `{"grant_id":"` + grantID + `"}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "grant:revoke", "cluster", "-", "op-grant-revoke", 0, revokePayload, true); w.Code != http.StatusAccepted {
		t.Fatalf("grant revoke: %d %s", w.Code, w.Body.String())
	}
	revokeEvent := httpSignArray(t, f.root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", grantID, uint64(2), "revoke", grantToken})
	if err := store.ApplyAuthorityEvent(ctx, revokeEvent); err != nil {
		t.Fatal(err)
	}
	_, revokeOp := pollOperation(t, f, cookie, "op-grant-revoke")
	if revokeOp["status"] != "Applied" {
		t.Fatalf("grant revoke not applied: %+v", revokeOp)
	}
	active, _ = reg.GrantActive(ctx, "lab", grantID, grantToken)
	if active {
		t.Fatal("grant still active after revoke")
	}

	// Trust checkpoint pending -> operator signs -> freshness read updates.
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "trust:checkpoint", "cluster", "trust", "op-checkpoint", 0, `{}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("checkpoint command: %d %s", w.Code, w.Body.String())
	}
	_, cpOp := pollOperation(t, f, cookie, "op-checkpoint")
	cpResult, _ := cpOp["result"].(map[string]any)
	cpPending, _ := cpResult["pending_authority"].(map[string]any)
	challenge, _ := cpPending["challenge"].(string)
	if challenge == "" {
		t.Fatalf("checkpoint handoff: %+v", cpOp)
	}
	cpPayload, err := reg.CheckpointPayload(ctx, "node-a", challenge, f.now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cpToken := httpSignArray(t, f.root, trust.CheckpointType, cpPayload)
	if err := store.ApplyAuthorityEvent(ctx, cpToken); err != nil {
		t.Fatal(err)
	}
	_, cpOp = pollOperation(t, f, cookie, "op-checkpoint")
	if cpOp["status"] != "Applied" {
		t.Fatalf("checkpoint not applied: %+v", cpOp)
	}
	if err := fresh.RequireFresh(ctx); err != nil {
		t.Fatalf("freshness not updated: %v", err)
	}
	w = f.do(http.MethodGet, "/api/v1/trust", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"fresh":true`) || !strings.Contains(w.Body.String(), `"checkpoint_version":3`) {
		t.Fatalf("trust read: %d %s", w.Code, w.Body.String())
	}

	// Limit write, admin read, self read and actual profile-limit enforcement.
	limitPayload := `{"role":"user","limit_key":"profiles","value":0}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "limit:write", "cluster", "-", "op-limit", 0, limitPayload, true); w.Code != http.StatusAccepted {
		t.Fatalf("limit write: %d %s", w.Code, w.Body.String())
	}
	_, limitOp := pollOperation(t, f, cookie, "op-limit")
	if limitOp["status"] != "Applied" {
		t.Fatalf("limit not applied: %+v", limitOp)
	}
	w = f.do(http.MethodGet, "/api/v1/limits", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"subject_type":"role"`) || !strings.Contains(w.Body.String(), `"limit_key":"profiles"`) || !strings.Contains(w.Body.String(), `"value":0`) {
		t.Fatalf("limits read: %d %s", w.Code, w.Body.String())
	}
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	registry.active["user-1|self:limit:read"] = true
	w = f.do(http.MethodGet, "/api/v1/self/limits", "", nil, userCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"limit_key":"profiles"`) || !strings.Contains(w.Body.String(), `"used":0`) {
		t.Fatalf("self limits: %d %s", w.Code, w.Body.String())
	}
	registry.active["user-1|self:profile:create"] = true
	selfPayload := `{"name":"Blocked by limit","protocol":"awg","route":"Direct","owner_id":"node-a","profile_id":"p-limit"}`
	if w := f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", "p-limit", "op-over-limit", 0, selfPayload, true); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"limit_exceeded"`) {
		t.Fatalf("profile limit not enforced: %d %s", w.Code, w.Body.String())
	}
	// Raise limit with version fencing; retry same operation ID with new content conflicts.
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "limit:write", "cluster", "-", "op-limit-2", 1, `{"role":"user","limit_key":"profiles","value":1}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("limit update: %d %s", w.Code, w.Body.String())
	}
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "limit:write", "cluster", "-", "op-limit-2", 1, `{"role":"user","limit_key":"profiles","value":2}`, true); w.Code != http.StatusConflict {
		t.Fatalf("limit operation reuse: %d %s", w.Code, w.Body.String())
	}
	if w := f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", "p-limit", "op-under-limit", 0, selfPayload, true); w.Code != http.StatusAccepted {
		t.Fatalf("profile create under limit: %d %s", w.Code, w.Body.String())
	}

	// Cascade write create + switch with runtime observation and read data.
	cascadeCreate := `{"name":"Entry A → Exit B","entry_id":"node-a","exit_id":"node-c","protocol":"AmneziaWG","mode":"Double Hop","exits":[{"id":"node-c","priority":1},{"id":"node-a","priority":2}],"policy":{"version":1,"rules":[{"kind":"domain","value":"example.com","action":"Direct"},{"kind":"domain-suffix","value":"lab.invalid","action":"Cascade"},{"kind":"ip-cidr","value":"192.0.2.0/24","action":"Direct"},{"kind":"port","value":"443","action":"Cascade"},{"kind":"transport","value":"udp","action":"Cascade"}]}}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "cascade:write", "cluster", "cascade-1", "op-cascade-create", 0, cascadeCreate, true); w.Code != http.StatusAccepted {
		t.Fatalf("cascade create: %d %s", w.Code, w.Body.String())
	}
	_, cOp := pollOperation(t, f, cookie, "op-cascade-create")
	if cOp["status"] != "Applied" || len(gate.applied) != 1 || gate.applied[0].Protocol != "awg" || gate.applied[0].Version != 1 {
		t.Fatalf("cascade create result: %+v applied=%+v", cOp, gate.applied)
	}
	w = f.do(http.MethodGet, "/api/v1/cascades", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"cascade-1"`) || !strings.Contains(w.Body.String(), `"exit_id":"node-c"`) || !strings.Contains(w.Body.String(), `"profiles_count":0`) || !strings.Contains(w.Body.String(), `"version":1`) {
		t.Fatalf("cascades read: %d %s", w.Code, w.Body.String())
	}
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "cascade:write", "cluster", "cascade-1", "op-cascade-switch", 1, `{"exit_id":"node-a"}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("cascade switch: %d %s", w.Code, w.Body.String())
	}
	_, cOp = pollOperation(t, f, cookie, "op-cascade-switch")
	if cOp["status"] != "Applied" || len(gate.applied) != 2 || gate.applied[1].ManualExit != "node-a" || gate.applied[1].Version != 2 {
		t.Fatalf("cascade switch result: %+v", cOp)
	}
	w = f.do(http.MethodGet, "/api/v1/cascades", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"exit_id":"node-a"`) || !strings.Contains(w.Body.String(), `"version":2`) || !strings.Contains(w.Body.String(), `"stale":false`) {
		t.Fatalf("cascades after switch: %d %s", w.Code, w.Body.String())
	}
	// Automatic runtime failover is reflected by GET /api/v1/cascades without an admin mutation.
	gate.obs = &cascade.Observation{CascadeID: "cascade-1", Version: 2, PolicyVersion: 1, ActiveExit: "node-c", Status: "active", LastSwitchReason: "failover"}
	w = f.do(http.MethodGet, "/api/v1/cascades", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"exit_id":"node-c"`) || !strings.Contains(w.Body.String(), `"stale":false`) {
		t.Fatalf("cascades live failover: %d %s", w.Code, w.Body.String())
	}
	// Runtime unavailable: stale fallback with last known observation.
	gate.observeErr = errors.New("runtime unavailable")
	w = f.do(http.MethodGet, "/api/v1/cascades", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stale":true`) || !strings.Contains(w.Body.String(), `"runtime_error"`) {
		t.Fatalf("cascades stale fallback: %d %s", w.Code, w.Body.String())
	}
	gate.observeErr = nil
	// Invalid cascade policy is rejected with 400 and changes nothing.
	badCascade := `{"name":"Bad","entry_id":"node-a","exit_id":"node-c","protocol":"awg","mode":"Double Hop","policy":{"version":1,"rules":[{"kind":"process","value":"curl","action":"Direct"}]}}`
	if w := f.adminCommand(t, cookie, csrf, "admin-1", "web-admin", "cascade:write", "cluster", "cascade-2", "op-cascade-bad", 0, badCascade, true); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid cascade: %d %s", w.Code, w.Body.String())
	}
	if _, err := store.Operation(ctx, "op-cascade-bad"); err == nil {
		t.Fatal("invalid cascade operation persisted")
	}
	if len(gate.applied) != 2 {
		t.Fatalf("invalid cascade reached runtime: %d", len(gate.applied))
	}
}
