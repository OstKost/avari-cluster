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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type availabilityRegistryStub struct {
	nodes []trust.NodeRecord
	err   error
}

func (r availabilityRegistryStub) ListNodes(context.Context) ([]trust.NodeRecord, error) {
	return r.nodes, r.err
}

func enrollAvailabilityNode(t *testing.T, reg *trust.SignedRegistry, root ed25519.PrivateKey, id string) ([]byte, []byte) {
	t.Helper()
	tlsPub, _, _ := ed25519.GenerateKey(rand.Reader)
	spki, err := x509.MarshalPKIXPublicKey(tlsPub)
	if err != nil {
		t.Fatal(err)
	}
	resultPub, _, _ := ed25519.GenerateKey(rand.Reader)
	enroll := httpSignArray(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", id, uint64(1), "enroll", spki, []byte(resultPub)})
	if err := reg.ApplyMembership(context.Background(), enroll); err != nil {
		t.Fatal(err)
	}
	return spki, []byte(resultPub)
}

func revokeAvailabilityNode(t *testing.T, reg *trust.SignedRegistry, root ed25519.PrivateKey, id string, spki, signing []byte) {
	t.Helper()
	revoke := httpSignArray(t, root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", id, uint64(2), "revoke", spki, signing})
	if err := reg.ApplyMembership(context.Background(), revoke); err != nil {
		t.Fatal(err)
	}
}

func seedAvailabilityNodeMetadata(t *testing.T, store *admin.Store, root ed25519.PrivateKey, now time.Time, opID string, in admin.NodeInput) {
	t.Helper()
	payload, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	ctx := context.Background()
	op, _, err := store.CreateOperation(ctx, admin.OperationInput{
		OperationID: opID, Action: "node:write", ActorID: "admin-1", OwnerID: "cluster",
		TargetID: in.ID, ExpectedVersion: 0, PayloadDigest: hex.EncodeToString(sum[:]), Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := admin.DecodeNodePayload(op.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.HandleNodeWrite(ctx, op, decoded); err != nil {
		t.Fatal(err)
	}
	op, err = store.Operation(ctx, opID)
	if err != nil {
		t.Fatal(err)
	}
	var pending struct {
		PendingAuthority struct {
			SigningPayload admin.NodeEvent `json:"signing_payload"`
		} `json:"pending_authority"`
	}
	if err := json.Unmarshal(op.Result, &pending); err != nil {
		t.Fatal(err)
	}
	ev := pending.PendingAuthority.SigningPayload
	ev.IssuedAt, ev.Expires = now.Unix(), now.Add(10*time.Minute).Unix()
	token, err := admin.SignNodeEvent(root, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAuthorityEvent(ctx, token); err != nil {
		t.Fatal(err)
	}
	op, err = store.Operation(ctx, opID)
	if err != nil || op.Status != admin.StatusApplied {
		t.Fatalf("node metadata not applied: %+v %v", op, err)
	}
}

func seedAvailabilityCascade(t *testing.T, store *admin.Store, now time.Time) {
	t.Helper()
	payload := []byte(`{"name":"Entry A → Exit B","entry_id":"node-a","exit_id":"node-b","protocol":"AmneziaWG","mode":"Double Hop","exits":[{"id":"node-b","priority":1,"enabled":true},{"id":"node-a","priority":2,"enabled":true}],"policy":{"version":1,"rules":[{"kind":"domain","value":"example.com","action":"Direct"},{"kind":"domain-suffix","value":"lab.invalid","action":"Cascade"},{"kind":"ip-cidr","value":"192.0.2.0/24","action":"Direct"},{"kind":"port","value":"443","action":"Cascade"},{"kind":"transport","value":"udp","action":"Cascade"}]}}`)
	in, err := admin.DecodeCascadePayload(payload)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	ctx := context.Background()
	op, _, err := store.CreateOperation(ctx, admin.OperationInput{
		OperationID: "op-availability-cascade", Action: "cascade:write", ActorID: "admin-1", OwnerID: "cluster",
		TargetID: "cascade-availability", ExpectedVersion: 0, PayloadDigest: hex.EncodeToString(sum[:]), Payload: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.HandleCascadeWrite(ctx, op, in); err != nil {
		t.Fatal(err)
	}
	_ = now
}

type availabilityResponse struct {
	CheckedAt string           `json:"checked_at"`
	Stale     bool             `json:"stale"`
	Servers   []map[string]any `json:"servers"`
}

func decodeAvailability(t *testing.T, body []byte) availabilityResponse {
	t.Helper()
	var out availabilityResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode availability: %v (%s)", err, body)
	}
	return out
}

func availabilityServerByID(t *testing.T, servers []map[string]any, id string) map[string]any {
	t.Helper()
	for _, server := range servers {
		if server["id"] == id {
			return server
		}
	}
	t.Fatalf("server %q missing: %+v", id, servers)
	return nil
}

func TestAvailabilityAggregatesClusterServers(t *testing.T) {
	f, store, reg, _, _, _ := newAdminHTTPFixture(t)
	ctx := context.Background()
	now := f.now
	seedAvailabilityNodeMetadata(t, store, f.root, now, "op-meta-node-a", admin.NodeInput{
		ID: "node-a", Role: "Owner", Address: "local-hidden.lab.invalid:443", Access: "admin",
		Protocols: []string{"awg", "hy2"}, Name: "Локальный узел", Country: "Россия",
	})
	seedAvailabilityNodeMetadata(t, store, f.root, now, "op-meta-node-b", admin.NodeInput{
		ID: "node-b", Role: "Exit", Address: "exit-hidden.lab.invalid", Access: "exclusive",
		Protocols: []string{"hy2"}, Name: "Берлин", Country: "Германия",
	})
	seedAvailabilityNodeMetadata(t, store, f.root, now, "op-meta-node-c", admin.NodeInput{
		ID: "node-c", Role: "Entry", Address: "revoked-hidden.lab.invalid", Access: "public",
		Protocols: []string{"awg"}, Name: "Отозванный", Country: "Казахстан",
	})
	spkiC, signingC := enrollAvailabilityNode(t, reg, f.root, "node-c")
	revokeAvailabilityNode(t, reg, f.root, "node-c", spkiC, signingC)
	if _, _ = enrollAvailabilityNode(t, reg, f.root, "node-b"); len(spkiC) == 0 {
		t.Fatal("node-c enrollment missing")
	}
	// Registry-only node without admin metadata or local role.
	tlsPub, _, _ := ed25519.GenerateKey(rand.Reader)
	spkiD, _ := x509.MarshalPKIXPublicKey(tlsPub)
	resultPubD, _, _ := ed25519.GenerateKey(rand.Reader)
	enrollD := httpSignArray(t, f.root, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "node-d", uint64(1), "enroll", spkiD, []byte(resultPubD)})
	if err := reg.ApplyMembership(ctx, enrollD); err != nil {
		t.Fatal(err)
	}
	seedAvailabilityCascade(t, store, now)

	_, userCookie, _ := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	w := f.do(http.MethodGet, "/api/v1/self/availability", "", nil, userCookie)
	if w.Code != http.StatusOK {
		t.Fatalf("availability: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, forbidden := range []string{"address", "hidden.lab.invalid", "event_jws", "token"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("availability leaked %q: %s", forbidden, body)
		}
	}
	resp := decodeAvailability(t, w.Body.Bytes())
	if resp.Stale || resp.CheckedAt == "" {
		t.Fatalf("availability header: %+v", resp)
	}
	if len(resp.Servers) != 4 {
		t.Fatalf("servers: %+v", resp.Servers)
	}
	wantOrder := []string{"node-a", "node-b", "node-c", "node-d"}
	for i, id := range wantOrder {
		if resp.Servers[i]["id"] != id {
			t.Fatalf("server order[%d]=%v want %s: %+v", i, resp.Servers[i]["id"], id, resp.Servers)
		}
	}
	local := availabilityServerByID(t, resp.Servers, "node-a")
	if local["name"] != "Локальный узел" || local["country"] != "Россия" || local["role"] != "Owner" ||
		local["access"] != "admin" || local["status"] != "Available" || local["source"] != "Local" ||
		local["supports_direct"] != true || local["supports_double_hop"] != true || local["at"] == "" {
		t.Fatalf("local availability server: %+v", local)
	}
	active := availabilityServerByID(t, resp.Servers, "node-b")
	if active["name"] != "Берлин" || active["country"] != "Германия" || active["role"] != "Exit" ||
		active["access"] != "exclusive" || active["status"] != "Available" || active["source"] != "Metadata" ||
		active["supports_direct"] != true || active["supports_double_hop"] != true {
		t.Fatalf("active availability server: %+v", active)
	}
	revoked := availabilityServerByID(t, resp.Servers, "node-c")
	if revoked["status"] != "Unavailable" || revoked["reason"] != "membership revoked" ||
		revoked["supports_direct"] != false || revoked["supports_double_hop"] != false || revoked["name"] != "Отозванный" {
		t.Fatalf("revoked availability server: %+v", revoked)
	}
	registryOnly := availabilityServerByID(t, resp.Servers, "node-d")
	if registryOnly["name"] != "node-d" || registryOnly["role"] != "Node" || registryOnly["access"] != "public" ||
		registryOnly["source"] != "Registry" || registryOnly["status"] != "Available" || registryOnly["supports_direct"] != false {
		t.Fatalf("registry availability server: %+v", registryOnly)
	}

	_, adminCookie, _ := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	nodesResp := f.do(http.MethodGet, "/api/v1/nodes", "", nil, adminCookie)
	if nodesResp.Code != http.StatusOK || !strings.Contains(nodesResp.Body.String(), `"name":"Берлин"`) ||
		!strings.Contains(nodesResp.Body.String(), `"country":"Германия"`) {
		t.Fatalf("nodes projection display metadata: %d %s", nodesResp.Code, nodesResp.Body.String())
	}
}

func TestAvailabilityLocalOnlyFallbackAndPartialStale(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0).UTC()
	view := httpapi.AvailabilityView(ctx, "node-solo", nil, nil, now)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "address") {
		t.Fatalf("local fallback exposed address: %s", raw)
	}
	fallback := decodeAvailability(t, raw)
	if fallback.Stale || len(fallback.Servers) != 1 {
		t.Fatalf("local fallback: %+v", fallback)
	}
	solo := fallback.Servers[0]
	protocols, _ := solo["protocols"].([]any)
	if solo["id"] != "node-solo" || solo["name"] != "node-solo" || solo["role"] != "Owner" ||
		solo["status"] != "Available" || solo["source"] != "Local" || len(protocols) == 0 ||
		solo["supports_direct"] != true {
		t.Fatalf("local fallback server: %+v", solo)
	}

	f, store, _, _, _, _ := newAdminHTTPFixture(t)
	seedAvailabilityNodeMetadata(t, store, f.root, now, "op-meta-partial", admin.NodeInput{
		ID: "node-b", Role: "Exit", Address: "partial-hidden.lab.invalid", Access: "public",
		Protocols: []string{"awg"}, Name: "Белград", Country: "Сербия",
	})
	partial := httpapi.AvailabilityView(ctx, "node-a", store, availabilityRegistryStub{err: errors.New("registry secret path")}, now)
	raw, _ = json.Marshal(partial)
	if strings.Contains(string(raw), "registry secret") || strings.Contains(string(raw), "address") || strings.Contains(string(raw), "partial-hidden") {
		t.Fatalf("partial availability leaked details: %s", raw)
	}
	decodedPartial := decodeAvailability(t, raw)
	if !decodedPartial.Stale || len(decodedPartial.Servers) != 2 {
		t.Fatalf("partial stale availability: %+v", decodedPartial)
	}
	if availabilityServerByID(t, decodedPartial.Servers, "node-b")["country"] != "Сербия" {
		t.Fatalf("metadata node missing from partial result: %+v", decodedPartial.Servers)
	}

	pub := f.root.Public().(ed25519.PublicKey)
	closed, err := admin.Open(filepath.Join(t.TempDir(), "closed-admin.db"), "lab", "node-a", pub, func() time.Time { return now }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	registry := availabilityRegistryStub{nodes: []trust.NodeRecord{
		{NodeID: "node-a", Subject: "node-a", Role: "node", Status: "Active"},
		{NodeID: "node-b", Subject: "node-b", Role: "node", Status: "Active"},
	}}
	closedView := httpapi.AvailabilityView(ctx, "node-a", closed, registry, now)
	raw, _ = json.Marshal(closedView)
	if strings.Contains(string(raw), "sql:") || strings.Contains(string(raw), "database") {
		t.Fatalf("admin failure leaked SQL details: %s", raw)
	}
	decodedClosed := decodeAvailability(t, raw)
	if !decodedClosed.Stale || len(decodedClosed.Servers) != 2 {
		t.Fatalf("closed admin availability: %+v", decodedClosed)
	}
	if availabilityServerByID(t, decodedClosed.Servers, "node-a")["source"] != "Local" ||
		availabilityServerByID(t, decodedClosed.Servers, "node-b")["source"] != "Registry" {
		t.Fatalf("closed admin sources: %+v", decodedClosed.Servers)
	}
}

func TestSelfProfileCreateValidatesServerSelection(t *testing.T) {
	f, _, reg, _, _, _ := newAdminHTTPFixture(t)
	f.auth.Registry = reg
	spkiC, signingC := enrollAvailabilityNode(t, reg, f.root, "node-c")
	revokeAvailabilityNode(t, reg, f.root, "node-c", spkiC, signingC)
	if _, _ = enrollAvailabilityNode(t, reg, f.root, "node-b"); len(spkiC) == 0 {
		t.Fatal("node-b enrollment missing")
	}
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	ctx := context.Background()

	unknownPayload := `{"name":"Unknown server","protocol":"awg","route":"Direct","owner_id":"node-a","profile_id":"p-sel-unknown","server_id":"node-missing"}`
	w := f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", "p-sel-unknown", "op-sel-unknown", 0, unknownPayload, true)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"invalid_request"`) || !strings.Contains(w.Body.String(), "unknown server_id") {
		t.Fatalf("unknown server selection: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Get(ctx, "op-sel-unknown"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown server operation persisted: %v", err)
	}

	unavailablePayload := `{"name":"Revoked server","protocol":"awg","route":"Double Hop","owner_id":"node-a","profile_id":"p-sel-unavailable","server_id":"node-c"}`
	w = f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", "p-sel-unavailable", "op-sel-unavailable", 0, unavailablePayload, true)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"invalid_request"`) || !strings.Contains(w.Body.String(), "server unavailable") {
		t.Fatalf("unavailable server selection: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Get(ctx, "op-sel-unavailable"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unavailable server operation persisted: %v", err)
	}

	// Empty server_id remains allowed, as do Direct/Double Hop routes for valid servers.
	cases := []struct {
		id, op, profile, route, serverID string
	}{
		{"empty", "op-sel-empty", "p-sel-empty", "Direct", ""},
		{"direct", "op-sel-direct", "p-sel-direct", "Direct", "node-b"},
		{"double", "op-sel-double", "p-sel-double", "Double Hop", "node-a"},
	}
	for _, tc := range cases {
		serverField := ""
		if tc.serverID != "" {
			serverField = `,"server_id":"` + tc.serverID + `"`
		}
		payload := `{"name":"Allowed ` + tc.id + `","protocol":"awg","route":"` + tc.route + `","owner_id":"node-a","profile_id":"` + tc.profile + `"` + serverField + `}`
		w := f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", tc.profile, tc.op, 0, payload, true)
		if w.Code != http.StatusAccepted {
			t.Fatalf("allowed selection %s: %d %s", tc.id, w.Code, w.Body.String())
		}
	}
	// Unavailable server with Double Hop is also rejected.
	doubleUnavailable := `{"name":"Revoked double","protocol":"awg","route":"Double Hop","owner_id":"node-a","profile_id":"p-sel-double-bad","server_id":"node-c"}`
	if w := f.adminCommand(t, userCookie, userCSRF, "user-1", "user", "self:profile:create", "node-a", "p-sel-double-bad", "op-sel-double-bad", 0, doubleUnavailable, true); w.Code != http.StatusBadRequest {
		t.Fatalf("unavailable double hop selection: %d %s", w.Code, w.Body.String())
	}
}
