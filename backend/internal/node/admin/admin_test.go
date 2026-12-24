package admin

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cascadepkg "github.com/OstKost/avari-cluster/backend/internal/cascade"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

type testEnv struct {
	t      *testing.T
	ctx    context.Context
	reg    *trust.SignedRegistry
	store  *Store
	now    time.Time
	root   ed25519.PrivateKey
	gate   *fakeCascadeGate
	fresh  *trust.Freshness
	clock  func() time.Time
	regDir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", pub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	now := time.Unix(1_700_000_000, 0)
	env := &testEnv{t: t, ctx: context.Background(), reg: reg, now: now, root: priv, gate: &fakeCascadeGate{auto: true}}
	env.clock = func() time.Time { return env.now }
	// Enroll node-a and node-b in the node registry.
	for _, id := range []string{"node-a", "node-b"} {
		env.enrollNode(id)
	}
	store, err := Open(filepath.Join(t.TempDir(), "admin.db"), "lab", "node-a", pub, env.clock, reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	store.SetCascadeGate(env.gate)
	fresh, err := trust.NewFreshness(reg, "node-a", 5*time.Minute, env.clock)
	if err != nil {
		t.Fatal(err)
	}
	env.fresh = fresh
	store.SetFreshness(fresh)
	env.store = store
	return env
}

func (e *testEnv) signArray(typ string, fields []any) string {
	e.t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.signRaw(typ, raw)
}

func (e *testEnv) signRaw(typ string, raw []byte) string {
	e.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: e.root}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		e.t.Fatal(err)
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		e.t.Fatal(err)
	}
	out, err := signed.CompactSerialize()
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *testEnv) enrollNode(id string) {
	e.t.Helper()
	tlsPub, _, _ := ed25519.GenerateKey(rand.Reader)
	spki, err := x509.MarshalPKIXPublicKey(tlsPub)
	if err != nil {
		e.t.Fatal(err)
	}
	resultPub, _, _ := ed25519.GenerateKey(rand.Reader)
	token := e.signArray("avari-node-event-v1", []any{"avari-node-event-v1", "lab", id, uint64(1), "enroll", spki, []byte(resultPub)})
	if err := e.reg.ApplyMembership(e.ctx, token); err != nil {
		e.t.Fatal(err)
	}
}

func digestOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (e *testEnv) createOp(action, actor, grant, owner, target string, expected uint64, payload []byte) (Operation, bool) {
	e.t.Helper()
	op, created, err := e.store.CreateOperation(e.ctx, OperationInput{
		OperationID: "op-" + action + "-" + target + "-" + time.Duration(expected).String(),
		Action:      action, ActorID: actor, GrantID: grant, OwnerID: owner, TargetID: target,
		ExpectedVersion: expected, PayloadDigest: digestOf(payload), Payload: payload,
	})
	if err != nil && !errors.Is(err, ErrConflict) {
		e.t.Fatal(err)
	}
	return op, created
}

func (e *testEnv) createNamedOp(opID, action, actor, grant, owner, target string, expected uint64, payload []byte) (Operation, bool) {
	e.t.Helper()
	op, created, err := e.store.CreateOperation(e.ctx, OperationInput{
		OperationID: opID, Action: action, ActorID: actor, GrantID: grant, OwnerID: owner, TargetID: target,
		ExpectedVersion: expected, PayloadDigest: digestOf(payload), Payload: payload,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return op, created
}

type fakeCascadeGate struct {
	applied    []cascadepkg.Config
	applyErr   error
	observeErr error
	obs        *cascadepkg.Observation
	auto       bool
}

func (g *fakeCascadeGate) ApplyCascade(_ context.Context, cfg cascadepkg.Config) error {
	if g.applyErr != nil {
		return g.applyErr
	}
	g.applied = append(g.applied, cfg)
	if g.auto || g.obs == nil {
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
		g.obs = &cascadepkg.Observation{CascadeID: cfg.CascadeID, Version: cfg.Version, PolicyVersion: cfg.PolicyVersion, ActiveExit: active, Status: status, OperationID: cfg.OperationID}
	}
	return nil
}

func (g *fakeCascadeGate) ObserveCascade(_ context.Context, _ string) (*cascadepkg.Observation, error) {
	if g.observeErr != nil {
		return nil, g.observeErr
	}
	return g.obs, nil
}

func TestMembershipSignedHandoffVersionAndRevocation(t *testing.T) {
	e := newTestEnv(t)
	payload := []byte(`{"subject":"admin-2","role":"admin","status":"Pending","note":"join"}`)
	op, created := e.createNamedOp("op-mem-1", "membership:write", "admin-1", "g-admin", "cluster", "admin-2", 0, payload)
	if !created {
		t.Fatal("operation not created")
	}
	in, err := DecodeMembershipPayload(op.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.ValidateMembershipInput(in, "admin-1", 0, e.store.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.store.HandleMembershipWrite(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-mem-1")
	if op.Status != StatusAccepted {
		t.Fatalf("unsigned membership applied: %+v", op)
	}
	var pending struct {
		PendingAuthority struct {
			AuthorityRequired bool            `json:"authority_required"`
			SigningPayload    MembershipEvent `json:"signing_payload"`
		} `json:"pending_authority"`
	}
	if err := json.Unmarshal(op.Result, &pending); err != nil || !pending.PendingAuthority.AuthorityRequired || pending.PendingAuthority.SigningPayload.Version != 1 {
		t.Fatalf("missing handoff: %s %v", op.Result, err)
	}
	ev := pending.PendingAuthority.SigningPayload
	ev.IssuedAt, ev.Expires = e.now.Unix(), e.now.Add(10*time.Minute).Unix()
	token, err := SignMembershipEvent(e.root, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.ApplyAuthorityEvent(e.ctx, token); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-mem-1")
	if op.Status != StatusApplied {
		t.Fatalf("membership not applied: %+v", op)
	}
	list, err := e.store.ListMemberships(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range list {
		if m.Subject == "admin-2" && m.Status == "Pending" && m.Role == "admin" && m.Version == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("membership missing: %+v", list)
	}
	// Idempotent replay returns the same operation; changed content conflicts.
	if _, created, err := e.store.CreateOperation(e.ctx, OperationInput{OperationID: "op-mem-1", Action: "membership:write", ActorID: "admin-1", GrantID: "g-admin", OwnerID: "cluster", TargetID: "admin-2", ExpectedVersion: 0, PayloadDigest: digestOf(payload), Payload: payload}); err != nil || created {
		t.Fatalf("replay: created=%v err=%v", created, err)
	}
	changed := []byte(`{"subject":"admin-2","role":"user","status":"Pending"}`)
	if _, _, err := e.store.CreateOperation(e.ctx, OperationInput{OperationID: "op-mem-1", Action: "membership:write", ActorID: "admin-1", GrantID: "g-admin", OwnerID: "cluster", TargetID: "admin-2", ExpectedVersion: 0, PayloadDigest: digestOf(changed), Payload: changed}); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed replay: %v", err)
	}
	// Stale expected version is rejected even with a signed event.
	stalePayload := []byte(`{"subject":"admin-2","role":"admin","status":"Revoked"}`)
	stale, _ := e.createNamedOp("op-mem-stale", "membership:write", "admin-1", "g-admin", "cluster", "admin-2", 0, stalePayload)
	staleIn, _ := DecodeMembershipPayload(stale.Payload)
	staleIn.AuthorityEvent = "not-required-for-version-check"
	// Remove event to reach version check; use a real signed event matching version 2 but expected 0.
	ev2 := MembershipEvent{Typ: MembershipEventType, Cluster: "lab", OperationID: "op-mem-stale", ActorID: "admin-1", Subject: "admin-2", Version: 2, Role: "admin", Status: "Revoked", IssuedAt: e.now.Unix(), Expires: e.now.Add(time.Minute).Unix()}
	tok2, _ := SignMembershipEvent(e.root, ev2)
	staleIn.AuthorityEvent = tok2
	if err := e.store.HandleMembershipWrite(e.ctx, stale, staleIn); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale expected version accepted: %v", err)
	}
	// Revocation rejects the member's pending operations.
	otherPayload := []byte(`{"id":"node-c","role":"Entry","address":"entry-c.lab.invalid","access":"public","protocols":["awg"]}`)
	if _, created := e.createNamedOp("op-admin2-pending", "node:write", "admin-2", "g-admin2", "cluster", "node-c", 0, otherPayload); !created {
		t.Fatal("pending op for admin-2 not created")
	}
	revokePayload := []byte(`{"subject":"admin-2","role":"admin","status":"Revoked"}`)
	revokeOp, created := e.createNamedOp("op-mem-revoke", "membership:write", "admin-1", "g-admin", "cluster", "admin-2", 1, revokePayload)
	if !created {
		t.Fatal("revoke op not created")
	}
	revokeIn, _ := DecodeMembershipPayload(revokeOp.Payload)
	revokeEv := MembershipEvent{Typ: MembershipEventType, Cluster: "lab", OperationID: "op-mem-revoke", ActorID: "admin-1", Subject: "admin-2", Version: 2, Role: "admin", Status: "Revoked", IssuedAt: e.now.Unix(), Expires: e.now.Add(time.Minute).Unix()}
	revokeToken, _ := SignMembershipEvent(e.root, revokeEv)
	revokeIn.AuthorityEvent = revokeToken
	if err := e.store.HandleMembershipWrite(e.ctx, revokeOp, revokeIn); err != nil {
		t.Fatal(err)
	}
	revokedOp, _ := e.store.Operation(e.ctx, "op-mem-revoke")
	if revokedOp.Status != StatusApplied {
		t.Fatalf("revoke not applied: %+v", revokedOp)
	}
	if revoked, err := e.store.MembershipRevoked(e.ctx, "admin-2"); err != nil || !revoked {
		t.Fatalf("membership revoke status: %v %v", revoked, err)
	}
	if revoked, err := e.store.MembershipRevoked(e.ctx, "never-seen"); err != nil || revoked {
		t.Fatalf("absent membership blocked: %v %v", revoked, err)
	}
	pendingOp, _ := e.store.Operation(e.ctx, "op-admin2-pending")
	if pendingOp.Status != StatusConflict {
		t.Fatalf("pending operation not blocked by revocation: %+v", pendingOp)
	}
	// Invalid values are rejected before state changes.
	if err := e.store.ValidateMembershipInput(MembershipInput{Subject: "x", Role: "root", Status: "Active"}, "admin-1", 0, e.now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid role accepted: %v", err)
	}
}

func TestNodeMetadataSignedHandoffAndValidation(t *testing.T) {
	e := newTestEnv(t)
	payload := []byte(`{"id":"node-c","role":"Entry","address":"entry-c.lab.invalid:443","access":"public","protocols":["awg","Hysteria 2"],"name":"Москва Точка","country":"Россия"}`)
	op, created := e.createNamedOp("op-node-1", "node:write", "admin-1", "g-admin", "cluster", "node-c", 0, payload)
	if !created {
		t.Fatal("node op not created")
	}
	in, err := DecodeNodePayload(op.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "Москва Точка" || in.Country != "Россия" {
		t.Fatalf("decoded display metadata: %+v", in)
	}
	if err := e.store.HandleNodeWrite(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-node-1")
	var pending struct {
		PendingAuthority struct {
			SigningPayload NodeEvent `json:"signing_payload"`
		} `json:"pending_authority"`
	}
	if err := json.Unmarshal(op.Result, &pending); err != nil {
		t.Fatal(err)
	}
	ev := pending.PendingAuthority.SigningPayload
	if ev.Name != "Москва Точка" || ev.Country != "Россия" {
		t.Fatalf("handoff missing display metadata: %+v", ev)
	}
	ev.IssuedAt, ev.Expires = e.now.Unix(), e.now.Add(10*time.Minute).Unix()
	token, err := SignNodeEvent(e.root, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.ApplyAuthorityEvent(e.ctx, token); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-node-1")
	if op.Status != StatusApplied {
		t.Fatalf("node not applied: %+v", op)
	}
	metas, err := e.store.ListNodeMetadata(e.ctx)
	if err != nil || len(metas) != 1 || metas[0].ID != "node-c" || metas[0].Role != "Entry" || metas[0].Address != "entry-c.lab.invalid:443" || metas[0].Version != 1 || len(metas[0].Protocols) != 2 || metas[0].Name != "Москва Точка" || metas[0].Country != "Россия" {
		t.Fatalf("metadata: %+v %v", metas, err)
	}
	// Signed update bumps version with optimistic concurrency and clears old
	// optional display fields when omitted by the payload and event.
	updatePayload := []byte(`{"id":"node-c","role":"Exit","address":"exit-c.lab.invalid","access":"exclusive","protocols":["amneziawg","hy2"]}`)
	updateOp, created := e.createNamedOp("op-node-2", "node:write", "admin-1", "g-admin", "cluster", "node-c", 1, updatePayload)
	if !created {
		t.Fatal("update op not created")
	}
	updateIn, _ := DecodeNodePayload(updateOp.Payload)
	updateEv := NodeEvent{Typ: NodeEventType, Cluster: "lab", OperationID: "op-node-2", ActorID: "admin-1", NodeID: "node-c", Version: 2, Role: "Exit", Address: "exit-c.lab.invalid", Access: "exclusive", Protocols: []string{"AmneziaWG", "Hysteria 2"}, IssuedAt: e.now.Unix(), Expires: e.now.Add(time.Minute).Unix()}
	updateToken, _ := SignNodeEvent(e.root, updateEv)
	updateIn.AuthorityEvent = updateToken
	if err := e.store.HandleNodeWrite(e.ctx, updateOp, updateIn); err != nil {
		t.Fatal(err)
	}
	metas, _ = e.store.ListNodeMetadata(e.ctx)
	if len(metas) != 1 || metas[0].Role != "Exit" || metas[0].Access != "exclusive" || metas[0].Version != 2 || metas[0].Name != "" || metas[0].Country != "" {
		t.Fatalf("updated metadata: %+v", metas)
	}
	// Maximum Unicode display lengths are accepted; oversized or control text is rejected.
	if err := e.store.ValidateNodeInput(NodeInput{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}, Name: strings.Repeat("я", 128), Country: strings.Repeat("ж", 64)}, Operation{TargetID: "node-c"}); err != nil {
		t.Fatalf("max display fields rejected: %v", err)
	}
	// Strict validation rejects URI junk, userinfo, zones, bad ports, duplicate protocols and invalid display text.
	badInputs := []NodeInput{
		{ID: "node-c", Role: "Entry", Address: "https://user@host/path", Access: "public", Protocols: []string{"awg"}},
		{ID: "node-c", Role: "Entry", Address: "host:99999", Access: "public", Protocols: []string{"awg"}},
		{ID: "node-c", Role: "Entry", Address: "fe80::1%eth0", Access: "public", Protocols: []string{"awg"}},
		{ID: "node-c", Role: "Entry", Address: "host#frag", Access: "public", Protocols: []string{"awg"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg", "AmneziaWG"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{}},
		{ID: "node-c", Role: "Node", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "admin", Protocols: []string{"vless+reality", "awg", "hy2", "mieru", "awg"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"vless+reality"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"VLESS + REALITY"}},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}, Name: strings.Repeat("я", 129)},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}, Country: strings.Repeat("ж", 65)},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}, Name: "bad\nname"},
		{ID: "node-c", Role: "Entry", Address: "ok.lab.invalid", Access: "public", Protocols: []string{"awg"}, Country: "bad\x00country"},
	}
	for i, bad := range badInputs {
		if err := e.store.ValidateNodeInput(bad, Operation{TargetID: "node-c"}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("case %d accepted: %+v", i, bad)
		}
	}
}

func TestOpenMigratesLegacyNodesTablePreservingRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE nodes(
		node_id TEXT PRIMARY KEY NOT NULL,
		role TEXT NOT NULL,
		address TEXT NOT NULL,
		access TEXT NOT NULL,
		protocols_json TEXT NOT NULL,
		version INTEGER NOT NULL,
		event_jws TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nodes(node_id,role,address,access,protocols_json,version,event_jws,updated_at)
		VALUES('node-legacy','Entry','legacy.lab.invalid','public','["awg"]',1,'legacy-token','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Unix(1_700_000_000, 0) }
	openAndCheck := func() {
		t.Helper()
		store, err := Open(path, "lab", "node-legacy", pub, now, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		metas, err := store.ListNodeMetadata(context.Background())
		if err != nil || len(metas) != 1 || metas[0].ID != "node-legacy" || metas[0].Role != "Entry" ||
			metas[0].Address != "legacy.lab.invalid" || metas[0].Name != "" || metas[0].Country != "" ||
			len(metas[0].Protocols) != 1 || metas[0].Protocols[0] != "awg" || metas[0].Version != 1 {
			t.Fatalf("migrated metadata: %+v %v", metas, err)
		}
	}
	openAndCheck()
	// Opening an already migrated database is idempotent.
	openAndCheck()
}

func grantEvent(e *testEnv, action string, version uint64, grantID, grant string) string {
	return e.signArray("avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", grantID, version, action, grant})
}

func TestGrantIssueRevokeHandoffAndPolicies(t *testing.T) {
	e := newTestEnv(t)
	payload := []byte(`{"actor_id":"admin-2","action":"membership:read","role":"admin","owner_id":"cluster"}`)
	in, err := DecodeGrantIssuePayload(payload)
	if err != nil {
		t.Fatal(err)
	}
	grantID, err := e.store.PrepareGrantIssue("op-grant-1", "admin-1", "cluster", 0, &in)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := json.Marshal(in)
	op, created := e.createNamedOp("op-grant-1", "grant:issue", "admin-1", "g-admin", "cluster", grantID, 0, stored)
	if !created {
		t.Fatal("grant op not created")
	}
	if err := e.store.HandleGrantIssue(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-grant-1")
	if op.Status != StatusAccepted {
		t.Fatalf("unsigned grant issued: %+v", op)
	}
	grantToken, err := trust.SignGrantV3(e.root, trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "lab", GrantID: grantID, ActorID: "admin-2", OwnerID: "cluster", ProfileID: "*",
		Action: "membership:read", Role: "admin", NotBefore: e.now.Add(-time.Minute).Unix(), NotAfter: in.NotAfter,
	})
	if err != nil {
		t.Fatal(err)
	}
	event := grantEvent(e, "issue", 1, grantID, grantToken)
	if err := e.store.ApplyAuthorityEvent(e.ctx, event); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-grant-1")
	if op.Status != StatusApplied {
		t.Fatalf("grant not applied: %+v", op)
	}
	active, err := e.reg.GrantActive(e.ctx, "lab", grantID, grantToken)
	if err != nil || !active {
		t.Fatalf("grant active=%v err=%v", active, err)
	}
	// Revocation ties to a pending op and rejects other pending admin ops using it.
	revokePayload := []byte(`{"grant_id":"` + grantID + `"}`)
	revokeOp, created := e.createNamedOp("op-grant-revoke", "grant:revoke", "admin-1", "g-admin", "cluster", grantID, 0, revokePayload)
	if !created {
		t.Fatal("revoke op not created")
	}
	revokeIn, _ := DecodeGrantRevokePayload(revokeOp.Payload)
	if err := e.store.HandleGrantRevoke(e.ctx, revokeOp, revokeIn); err != nil {
		t.Fatal(err)
	}
	otherPayload := []byte(`{"id":"node-d","role":"Exit","address":"exit-d.lab.invalid","access":"public","protocols":["awg"]}`)
	if _, created := e.createNamedOp("op-grant-user-pending", "node:write", "admin-2", grantID, "cluster", "node-d", 0, otherPayload); !created {
		t.Fatal("pending op not created")
	}
	revokeEvent := grantEvent(e, "revoke", 2, grantID, grantToken)
	if err := e.store.ApplyAuthorityEvent(e.ctx, revokeEvent); err != nil {
		t.Fatal(err)
	}
	revokeOp, _ = e.store.Operation(e.ctx, "op-grant-revoke")
	if revokeOp.Status != StatusApplied {
		t.Fatalf("revoke not applied: %+v", revokeOp)
	}
	active, _ = e.reg.GrantActive(e.ctx, "lab", grantID, grantToken)
	if active {
		t.Fatal("grant still active")
	}
	other, _ := e.store.Operation(e.ctx, "op-grant-user-pending")
	if other.Status != StatusConflict {
		t.Fatalf("pending op not blocked by grant revoke: %+v", other)
	}
	// Unknown/already revoked grant conflicts or not found; self-admin escalation blocked.
	if _, err := e.store.PrepareGrantIssue("op-self", "admin-1", "cluster", 0, &GrantIssueInput{ActorID: "admin-1", Action: "membership:read", Role: "admin"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self admin grant accepted: %v", err)
	}
	if _, err := e.store.PrepareGrantIssue("op-bad-role", "admin-1", "cluster", 0, &GrantIssueInput{ActorID: "user-9", Action: "create", Role: "user"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid role/action accepted: %v", err)
	}
	if _, err := e.store.PrepareGrantIssue("op-bad-action", "admin-1", "cluster", 0, &GrantIssueInput{ActorID: "user-9", Action: "root:all", Role: "admin"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid action accepted: %v", err)
	}
	if _, err := e.store.PrepareGrantIssue("op-bad-ttl", "admin-1", "cluster", 0, &GrantIssueInput{ActorID: "user-9", Action: "membership:read", Role: "admin", NotAfter: e.now.Add(31 * 24 * time.Hour).Unix()}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overlong TTL accepted: %v", err)
	}
	if _, err := e.store.PrepareGrantIssue("op-past", "admin-1", "cluster", 0, &GrantIssueInput{ActorID: "user-9", Action: "membership:read", Role: "admin", NotAfter: e.now.Add(-time.Second).Unix()}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("past TTL accepted: %v", err)
	}
	if err := e.store.HandleGrantRevoke(e.ctx, Operation{OperationID: "op-x", Status: StatusAccepted, TargetID: grantID}, GrantRevokeInput{GrantID: grantID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoked grant revoke accepted: %v", err)
	}
	if err := e.store.HandleGrantRevoke(e.ctx, Operation{OperationID: "op-x", Status: StatusAccepted, TargetID: "missing"}, GrantRevokeInput{GrantID: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown grant revoke: %v", err)
	}
	// Wrong signer is rejected.
	badEvent := e.signArrayWithKey(t, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", grantID, uint64(1), "issue", grantToken}, false)
	if err := e.store.ApplyAuthorityEvent(e.ctx, badEvent); err == nil {
		t.Fatal("wrong signer accepted")
	}
}

func (e *testEnv) signArrayWithKey(t *testing.T, typ string, fields []any, valid bool) string {
	t.Helper()
	key := e.root
	if !valid {
		_, key, _ = ed25519.GenerateKey(rand.Reader)
	}
	raw, _ := json.Marshal(fields)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := signed.CompactSerialize()
	return out
}

func (e *testEnv) checkpointToken(challenge string, at time.Time, ttl time.Duration) string {
	e.t.Helper()
	payload, err := e.reg.CheckpointPayload(e.ctx, "node-a", challenge, at, ttl)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.signArray(trust.CheckpointType, payload)
}

func TestCheckpointHandoffStalenessAndAudit(t *testing.T) {
	e := newTestEnv(t)
	payload := []byte(`{}`)
	op, created := e.createNamedOp("op-trust-1", "trust:checkpoint", "admin-1", "g-admin", "cluster", "trust-checkpoint", 0, payload)
	if !created {
		t.Fatal("checkpoint op not created")
	}
	in, _ := DecodeCheckpointPayload(payload)
	if err := e.store.HandleCheckpoint(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-trust-1")
	if op.Status != StatusAccepted {
		t.Fatalf("unsigned checkpoint applied: %+v", op)
	}
	var pending struct {
		PendingAuthority struct {
			Chunk     string `json:"challenge"`
			Authority bool   `json:"authority_required"`
		} `json:"pending_authority"`
	}
	if err := json.Unmarshal(op.Result, &pending); err != nil || !pending.PendingAuthority.Authority || pending.PendingAuthority.Chunk == "" {
		t.Fatalf("handoff: %s %v", op.Result, err)
	}
	token := e.checkpointToken(pending.PendingAuthority.Chunk, e.now, 5*time.Minute)
	if err := e.store.ApplyAuthorityEvent(e.ctx, token); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-trust-1")
	if op.Status != StatusApplied {
		t.Fatalf("checkpoint not applied: %+v", op)
	}
	if err := e.fresh.RequireFresh(e.ctx); err != nil {
		t.Fatalf("not fresh: %v", err)
	}
	audits, err := e.store.ListAudit(e.ctx, "op-trust-1", 10)
	if err != nil || len(audits) < 2 {
		t.Fatalf("audit: %+v %v", audits, err)
	}
	// A stale signed token for the current challenge is rejected with conflict.
	e.now = e.now.Add(10 * time.Minute)
	op2, _ := e.createNamedOp("op-trust-2", "trust:checkpoint", "admin-1", "g-admin", "cluster", "trust-checkpoint", 0, payload)
	in2 := CheckpointInput{Checkpoint: e.checkpointToken(e.fresh.Challenge(), e.now.Add(-time.Hour), 5*time.Minute)}
	if err := e.store.HandleCheckpoint(e.ctx, op2, in2); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired checkpoint accepted: %v", err)
	}
	// Malformed/unsigned token is forbidden, and an inline valid token applies.
	if err := e.store.HandleCheckpoint(e.ctx, op2, CheckpointInput{Checkpoint: "not-a-jws"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("malformed token: %v", err)
	}
	// Replay of a consumed checkpoint fails closed.
	if err := e.store.HandleCheckpoint(e.ctx, op2, CheckpointInput{Checkpoint: token}); err == nil {
		t.Fatal("replayed checkpoint accepted")
	}
	valid := e.checkpointToken(e.fresh.Challenge(), e.now, 5*time.Minute)
	in2.Checkpoint = valid
	// Use a fresh operation with same payload but a new op ID.
	op3, _ := e.createNamedOp("op-trust-3", "trust:checkpoint", "admin-1", "g-admin", "cluster", "trust-checkpoint", 0, payload)
	if err := e.store.HandleCheckpoint(e.ctx, op3, in2); err != nil {
		t.Fatalf("inline checkpoint: %v", err)
	}
	op3, _ = e.store.Operation(e.ctx, "op-trust-3")
	if op3.Status != StatusApplied {
		t.Fatalf("inline checkpoint not applied: %+v", op3)
	}
	// Audit contains no token or key material.
	raw, _ := json.Marshal(audits)
	if containsSecret(string(raw), token) || containsSecret(string(raw), "PRIVATE KEY") {
		t.Fatalf("secret in audit: %s", raw)
	}
}

func containsSecret(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

func TestLimitWriteNormalizationAndEnforcementView(t *testing.T) {
	e := newTestEnv(t)
	payload := []byte(`{"role":"user","limit_key":"profiles","value":2}`)
	in, err := DecodeLimitPayload(payload)
	if err != nil {
		t.Fatal(err)
	}
	target, err := e.store.LimitTarget(in)
	if err != nil || target != "role:user:profiles" {
		t.Fatalf("target=%q err=%v", target, err)
	}
	op, created := e.createNamedOp("op-limit-1", "limit:write", "admin-1", "g-admin", "cluster", target, 0, payload)
	if !created {
		t.Fatal("limit op not created")
	}
	if err := e.store.HandleLimitWrite(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-limit-1")
	if op.Status != StatusApplied {
		t.Fatalf("limit not applied: %+v", op)
	}
	if limit, found, err := e.store.FlexibleProfileLimit(e.ctx, "user-1", "user"); err != nil || !found || limit != 2 {
		t.Fatalf("role limit=%d found=%v err=%v", limit, found, err)
	}
	// Narrower user limit wins; widening user limit cannot exceed role limit.
	userIn := LimitInput{UserID: "user-1", LimitKey: "profiles", Value: ptrInt64(1)}
	userPayload, _ := json.Marshal(userIn)
	userTarget, _ := e.store.LimitTarget(userIn)
	userOp, _ := e.createNamedOp("op-limit-2", "limit:write", "admin-1", "g-admin", "cluster", userTarget, 0, userPayload)
	if err := e.store.HandleLimitWrite(e.ctx, userOp, userIn); err != nil {
		t.Fatal(err)
	}
	if limit, found, _ := e.store.FlexibleProfileLimit(e.ctx, "user-1", "user"); !found || limit != 1 {
		t.Fatalf("personal narrower limit=%d found=%v", limit, found)
	}
	wider := LimitInput{UserID: "user-1", LimitKey: "profiles", Value: ptrInt64(5)}
	widerPayload, _ := json.Marshal(wider)
	widerOp, _ := e.createNamedOp("op-limit-3", "limit:write", "admin-1", "g-admin", "cluster", userTarget, 1, widerPayload)
	if err := e.store.HandleLimitWrite(e.ctx, widerOp, wider); err != nil {
		t.Fatal(err)
	}
	if limit, _, _ := e.store.FlexibleProfileLimit(e.ctx, "user-1", "user"); limit != 2 {
		t.Fatalf("personal limit widened role bound: %d", limit)
	}
	// Optimistic concurrency.
	stale := LimitInput{Role: "user", LimitKey: "profiles", Value: ptrInt64(4)}
	stalePayload, _ := json.Marshal(stale)
	staleOp, _ := e.createNamedOp("op-limit-stale", "limit:write", "admin-1", "g-admin", "cluster", target, 0, stalePayload)
	if err := e.store.HandleLimitWrite(e.ctx, staleOp, stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale limit version accepted: %v", err)
	}
	for _, role := range []string{"standard", "premium", "exclusive", "test"} {
		if _, _, err := e.store.ValidateLimitInput(LimitInput{Role: role, LimitKey: "keys", Value: ptrInt64(6)}); err != nil {
			t.Fatalf("tariff limit role %q rejected: %v", role, err)
		}
	}
	for _, role := range []string{"admin", "user", "operator"} {
		if _, _, err := e.store.ValidateLimitInput(LimitInput{Role: role, LimitKey: "keys", Value: ptrInt64(6)}); err != nil {
			t.Fatalf("access limit role %q rejected: %v", role, err)
		}
	}
	for i, bad := range []LimitInput{
		{Role: "user", LimitKey: "gpu", Value: ptrInt64(1)},
		{Role: "user", UserID: "u", LimitKey: "profiles", Value: ptrInt64(1)},
		{Role: "user", LimitKey: "profiles", Value: ptrInt64(-1)},
		{Role: "root", LimitKey: "profiles", Value: ptrInt64(1)},
		{Role: "user", LimitKey: "profiles"},
	} {
		if _, _, err := e.store.ValidateLimitInput(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid limit %d accepted: %+v", i, bad)
		}
	}
	list, err := e.store.ListLimitsFor(e.ctx, "user-1", "user")
	if err != nil || len(list) != 2 {
		t.Fatalf("self limits: %+v %v", list, err)
	}
}

func ptrInt64(v int64) *int64 { return &v }

func TestCascadeDomainRuntimeFencingAndRecovery(t *testing.T) {
	e := newTestEnv(t)
	create := []byte(`{"name":"Entry A → Exit B","entry_id":"node-a","exit_id":"node-b","protocol":"AmneziaWG","mode":"Double Hop","exits":[{"id":"node-b","priority":1,"enabled":true},{"id":"node-a","priority":2,"enabled":true}],"policy":{"version":1,"rules":[{"kind":"domain","value":"example.com","action":"Direct"},{"kind":"domain-suffix","value":"lab.invalid","action":"Cascade"},{"kind":"ip-cidr","value":"192.0.2.0/24","action":"Direct"},{"kind":"port","value":"443","action":"Cascade"},{"kind":"transport","value":"udp","action":"Cascade"}]}}`)
	in, err := DecodeCascadePayload(create)
	if err != nil {
		t.Fatal(err)
	}
	op, created := e.createNamedOp("op-cascade-1", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 0, create)
	if !created {
		t.Fatal("cascade op not created")
	}
	if err := e.store.HandleCascadeWrite(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	op, _ = e.store.Operation(e.ctx, "op-cascade-1")
	if op.Status != StatusApplied {
		t.Fatalf("cascade not applied: %+v", op)
	}
	if len(e.gate.applied) != 1 || e.gate.applied[0].Version != 1 || e.gate.applied[0].Protocol != "awg" || e.gate.applied[0].PolicyVersion != 1 {
		t.Fatalf("runtime config: %+v", e.gate.applied)
	}
	list, err := e.store.ListCascades(e.ctx)
	if err != nil || len(list) != 1 || list[0].ExitID != "node-b" || list[0].Status != "Active" || list[0].Version != 1 || list[0].Protocol != "AmneziaWG" {
		t.Fatalf("cascades: %+v %v", list, err)
	}
	// Switch by manual exit; only observation confirms Applied.
	switchPayload := []byte(`{"exit_id":"node-a"}`)
	switchIn, _ := DecodeCascadePayload(switchPayload)
	op2, _ := e.createNamedOp("op-cascade-2", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 1, switchPayload)
	if err := e.store.HandleCascadeWrite(e.ctx, op2, switchIn); err != nil {
		t.Fatal(err)
	}
	op2, _ = e.store.Operation(e.ctx, "op-cascade-2")
	if op2.Status != StatusApplied || e.gate.applied[1].ManualExit != "node-a" || e.gate.applied[1].Version != 2 {
		t.Fatalf("switch: op=%+v cfg=%+v", op2, e.gate.applied[1])
	}
	list, _ = e.store.ListCascades(e.ctx)
	if list[0].ExitID != "node-a" || list[0].Version != 2 || list[0].LastSwitchAt == "" {
		t.Fatalf("after switch: %+v", list[0])
	}
	// Stale version conflicts, and runtime rejection marks Conflict.
	staleOp, _ := e.createNamedOp("op-cascade-stale", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 1, switchPayload)
	if err := e.store.HandleCascadeWrite(e.ctx, staleOp, switchIn); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale cascade version accepted: %v", err)
	}
	unhealthyPayload := []byte(`{"exit_id":"node-b"}`)
	unhealthyIn, _ := DecodeCascadePayload(unhealthyPayload)
	unhealthyOp, _ := e.createNamedOp("op-cascade-unhealthy", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 2, unhealthyPayload)
	e.gate.applyErr = cascadepkg.ErrUnhealthyExit
	if err := e.store.HandleCascadeWrite(e.ctx, unhealthyOp, unhealthyIn); !errors.Is(err, ErrConflict) {
		t.Fatalf("unhealthy switch: %v", err)
	}
	unhealthyOp, _ = e.store.Operation(e.ctx, "op-cascade-unhealthy")
	if unhealthyOp.Status != StatusConflict {
		t.Fatalf("unhealthy op status: %+v", unhealthyOp)
	}
	e.gate.applyErr = nil
	// Lost observation leaves Applying; reconciliation confirms only by Observe.
	e.gate.observeErr = errors.New("runtime unavailable")
	recoverPayload := []byte(`{"exit_id":"node-b"}`)
	recoverIn, _ := DecodeCascadePayload(recoverPayload)
	recoverOp, _ := e.createNamedOp("op-cascade-recover", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 2, recoverPayload)
	if err := e.store.HandleCascadeWrite(e.ctx, recoverOp, recoverIn); err != nil {
		t.Fatal(err)
	}
	recoverOp, _ = e.store.Operation(e.ctx, "op-cascade-recover")
	if recoverOp.Status != StatusApplying {
		t.Fatalf("expected Applying before observation: %+v", recoverOp)
	}
	e.gate.observeErr = nil
	e.gate.obs = &cascadepkg.Observation{CascadeID: "cascade-1", Version: 3, PolicyVersion: 1, ActiveExit: "node-b", Status: "active"}
	if err := e.store.ReconcileCascades(e.ctx); err != nil {
		t.Fatal(err)
	}
	recoverOp, _ = e.store.Operation(e.ctx, "op-cascade-recover")
	if recoverOp.Status != StatusApplied {
		t.Fatalf("recovery did not confirm: %+v", recoverOp)
	}
	// Invalid policy/duplicates/protocols and force-on-create are rejected fail-closed.
	badCreates := []string{
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Double Hop","policy":{"version":1,"rules":[{"kind":"process","value":"curl","action":"Direct"}]}}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"vless+reality","mode":"Double Hop"}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Direct"}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Double Hop","force":true,"exits":[{"id":"node-b","priority":1}]}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Double Hop","exits":[{"id":"node-b","priority":1},{"id":"node-b","priority":2}]}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Double Hop","exits":[{"id":"node-b","priority":0}]}`,
		`{"name":"bad","entry_id":"node-a","exit_id":"node-b","protocol":"awg","mode":"Double Hop","exits":[{"id":"node-x","priority":1}]}`,
	}
	for i, raw := range badCreates {
		payload := []byte(raw)
		in, err := DecodeCascadePayload(payload)
		if err != nil {
			continue
		}
		o, _ := e.createNamedOp("op-cascade-bad-"+string(rune('a'+i)), "cascade:write", "admin-1", "g-admin", "cluster", "cascade-bad-"+string(rune('a'+i)), 0, payload)
		if err := e.store.HandleCascadeWrite(e.ctx, o, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad cascade %d accepted: %v", i, err)
		}
	}
	// Policy update requires a higher version when content changes.
	permissionPolicy := []byte(`{"name":"Entry A → Exit B","policy":{"version":1,"rules":[{"kind":"domain-suffix","value":"other.invalid","action":"Direct"}]}}`)
	policyIn, _ := DecodeCascadePayload(permissionPolicy)
	policyOp, _ := e.createNamedOp("op-cascade-policy-stale", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 3, permissionPolicy)
	if err := e.store.HandleCascadeWrite(e.ctx, policyOp, policyIn); !errors.Is(err, ErrConflict) {
		t.Fatalf("policy version reuse accepted: %v", err)
	}
	policyV2 := []byte(`{"name":"Entry A → Exit B","policy":{"version":2,"rules":[{"kind":"domain-suffix","value":"other.invalid","action":"Direct"}]}}`)
	policyIn2, _ := DecodeCascadePayload(policyV2)
	e.gate.obs = nil
	policyOp2, _ := e.createNamedOp("op-cascade-policy-v2", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-1", 3, policyV2)
	if err := e.store.HandleCascadeWrite(e.ctx, policyOp2, policyIn2); err != nil {
		t.Fatal(err)
	}
	list, _ = e.store.ListCascades(e.ctx)
	if list[0].PolicyVersion != 2 || list[0].Version != 4 {
		t.Fatalf("policy update: %+v", list[0])
	}
}

func TestListCascadesReadsLiveObservationAndFallsBackStale(t *testing.T) {
	e := newTestEnv(t)
	create := []byte(`{"name":"Entry A → Exit B","entry_id":"node-a","exit_id":"node-b","protocol":"AmneziaWG","mode":"Double Hop","exits":[{"id":"node-b","priority":1,"enabled":true},{"id":"node-a","priority":2,"enabled":true}]}`)
	in, err := DecodeCascadePayload(create)
	if err != nil {
		t.Fatal(err)
	}
	op, _ := e.createNamedOp("op-cascade-live", "cascade:write", "admin-1", "g-admin", "cluster", "cascade-live", 0, create)
	if err := e.store.HandleCascadeWrite(e.ctx, op, in); err != nil {
		t.Fatal(err)
	}
	// Runtime fails over active exit without any new admin operation.
	e.gate.obs = &cascadepkg.Observation{CascadeID: "cascade-live", Version: 1, PolicyVersion: 1, ActiveExit: "node-a", Status: "active", LastSwitchReason: "failover"}
	list, stale, err := e.store.ListCascadesLive(e.ctx)
	if err != nil || stale || len(list) != 1 || list[0].ExitID != "node-a" || list[0].Status != "Active" {
		t.Fatalf("live cascades: list=%+v stale=%v err=%v", list, stale, err)
	}
	// Runtime unavailable: return last known observation marked stale, no mutation.
	e.gate.observeErr = errors.New("runtime unavailable")
	beforeOps, _ := e.store.ListAudit(e.ctx, "", 100)
	list, stale, err = e.store.ListCascadesLive(e.ctx)
	if err != nil || !stale || len(list) != 1 || list[0].ExitID != "node-b" {
		t.Fatalf("stale cascades: list=%+v stale=%v err=%v", list, stale, err)
	}
	afterOps, _ := e.store.ListAudit(e.ctx, "", 100)
	if len(beforeOps) != len(afterOps) {
		t.Fatalf("GET cascades created audit mutations: %d -> %d", len(beforeOps), len(afterOps))
	}
}
