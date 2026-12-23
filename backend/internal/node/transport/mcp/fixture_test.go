package mcp_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	_ "modernc.org/sqlite"
)

type auditEvent struct {
	ActorID string
	Action  string
	Outcome string
	Detail  string
}

type mcpFixture struct {
	t *testing.T

	now       time.Time
	accounts  *accounts.Store
	authPath  string
	storage   *storage.Store
	admin     *admin.Store
	registry  *trust.SignedRegistry
	freshness *trust.Freshness
	auth      *httpapi.AuthService
	clientAPI *httpapi.ClientAPI
	backend   mcptransport.Backend
	handler   *mcptransport.Handler
	artifacts *mcpaccess.ExportArtifactStore
	mux       *http.ServeMux
	auditMu   sync.Mutex
	audit     []auditEvent

	userToken       string
	userWriteToken  string
	userExpired     string
	userRevoked     string
	adminToken      string
	adminServersTok string
	resetID         string
	collectorSecret string
}

func mustCreateAccount(t *testing.T, store *accounts.Store, a accounts.Account) {
	t.Helper()
	if err := store.Create(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

func mustIssueToken(t *testing.T, store *accounts.Store, actorID, name string, scopes []string, ttl time.Duration, now time.Time) string {
	t.Helper()
	issued, err := store.IssueMCPToken(context.Background(), actorID, name, scopes, ttl, now)
	if err != nil {
		t.Fatal(err)
	}
	return issued.Token
}

func newMCPFixture(t *testing.T) *mcpFixture {
	t.Helper()
	ctx := context.Background()
	f := &mcpFixture{t: t, now: time.Unix(1_800_000_000, 0)}
	nowFunc := func() time.Time { return f.now }

	dir := t.TempDir()
	f.authPath = filepath.Join(dir, "auth.db")
	authStore, err := accounts.Open(f.authPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { authStore.Close() })
	f.accounts = authStore
	mustCreateAccount(t, authStore, accounts.Account{ActorID: "user-1", Login: "user1", Role: "user", Status: accounts.StatusActive, TelegramUserID: 42, DisplayName: "Alice"})
	mustCreateAccount(t, authStore, accounts.Account{ActorID: "user-2", Login: "user2", Role: "user", Status: accounts.StatusActive, TelegramUserID: 43, DisplayName: "Bob"})
	mustCreateAccount(t, authStore, accounts.Account{ActorID: "admin-1", Login: "admin1", Role: "admin", Status: accounts.StatusActive, TelegramUserID: 77, DisplayName: "Admin"})

	opStore, err := storage.Open(filepath.Join(dir, "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { opStore.Close() })
	f.storage = opStore
	mustAcceptDecide := func(cmd profiles.Command, decide bool) {
		t.Helper()
		if _, err := opStore.Accept(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		if decide {
			if _, err := opStore.Decide(ctx, "node-a", cmd.OperationID); err != nil {
				t.Fatal(err)
			}
		}
	}
	mustAcceptDecide(profiles.Command{OperationID: "op-create-p1", ProfileID: "p-1", OwnerID: "node-a", Protocol: "awg", Kind: profiles.Create, Name: "Laptop", Route: "Direct", UserID: "user-1", ServerID: "node-a"}, true)
	mustAcceptDecide(profiles.Command{OperationID: "op-pending-p", ProfileID: "p-pending", OwnerID: "node-a", Protocol: "awg", Kind: profiles.Create, Name: "Pending phone", Route: "Double Hop", UserID: "user-1", ServerID: "node-a"}, false)
	mustAcceptDecide(profiles.Command{OperationID: "op-foreign-p", ProfileID: "p-foreign", OwnerID: "node-a", Protocol: "awg", Kind: profiles.Create, Name: "Foreign", Route: "Direct", UserID: "user-2", ServerID: "node-a"}, true)

	rootPub, _, _ := ed25519.GenerateKey(rand.Reader)
	reg, err := trust.OpenRegistry(filepath.Join(dir, "trust.db"), "lab", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	f.registry = reg
	fresh, err := trust.NewFreshness(reg, "node-a", 5*time.Minute, nowFunc)
	if err != nil {
		t.Fatal(err)
	}
	f.freshness = fresh
	adminStore, err := admin.Open(filepath.Join(dir, "admin.db"), "lab", "node-a", rootPub, nowFunc, reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adminStore.Close() })
	f.admin = adminStore
	digest := strings.Repeat("a", 64)
	if _, _, err := adminStore.CreateOperation(ctx, admin.OperationInput{
		OperationID: "admin-op-1", Action: "limit:write", ActorID: "admin-1", OwnerID: "lab",
		TargetID: "user-1", PayloadDigest: digest, Payload: json.RawMessage(`{"limit_key":"keys"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := adminStore.Complete(ctx, "admin-op-1", "limit applied", map[string]any{"value": 1}); err != nil {
		t.Fatal(err)
	}

	if err := authStore.CreatePending(ctx, accounts.Account{ActorID: "reg-1", Login: "newuser", PasswordHash: "synthetic-password-hash", DisplayName: "New User"}); err != nil {
		t.Fatal(err)
	}
	reset, err := authStore.CreatePasswordReset(ctx, "user-1", "synthetic-reset-hash")
	if err != nil {
		t.Fatal(err)
	}
	f.resetID = reset.RequestID

	f.auth = &httpapi.AuthService{Accounts: authStore, Now: nowFunc}
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(collector.Close)
	f.collectorSecret = "collector-secret-token"
	f.clientAPI = &httpapi.ClientAPI{
		Auth: f.auth, Store: opStore, Admin: adminStore, Registry: reg, Freshness: fresh,
		NodeID: "node-a", ClusterID: "lab", CollectorURL: collector.URL, CollectorToken: f.collectorSecret,
		HTTPClient: &http.Client{Timeout: 500 * time.Millisecond}, Now: nowFunc,
	}
	backend := &mcptransport.NodeBackend{
		Store: opStore, Admin: adminStore, Auth: f.auth, Registry: reg, Freshness: fresh,
		ClientAPI: f.clientAPI, NodeID: "node-a", ClusterID: "lab", Now: nowFunc,
	}
	f.backend = backend
	f.artifacts = mcpaccess.NewExportArtifactStore(mcpaccess.ExportArtifactTTL, mcpaccess.ExportArtifactMaxEntries)
	handler, err := mcptransport.NewHandler(mcptransport.Options{
		Authenticate: mcptransport.TokenAuthenticator{Store: authStore, Now: nowFunc}.Authenticate,
		Backend:      backend,
		Resources:    f.artifacts,
		Audit: func(_ context.Context, actorID, action, outcome, detail string) error {
			f.auditMu.Lock()
			f.audit = append(f.audit, auditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
			f.auditMu.Unlock()
			return nil
		},
		Now: nowFunc,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.handler = handler
	f.mux = http.NewServeMux()
	f.mux.Handle("/mcp/v1", handler)

	f.userToken = mustIssueToken(t, authStore, "user-1", "user-agent", []string{mcpaccess.ScopeProfilesRead}, 90*24*time.Hour, f.now)
	f.userWriteToken = mustIssueToken(t, authStore, "user-1", "writer", []string{mcpaccess.ScopeProfilesWrite}, 90*24*time.Hour, f.now)
	f.userExpired = mustIssueToken(t, authStore, "user-1", "expired", []string{mcpaccess.ScopeProfilesRead}, time.Hour, f.now.Add(-2*time.Hour))
	revoked := mustIssueToken(t, authStore, "user-1", "revoked", []string{mcpaccess.ScopeProfilesRead}, 90*24*time.Hour, f.now)
	revokedRecord, err := authStore.ListMCPTokens(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range revokedRecord {
		if token.Name == "revoked" {
			if err := authStore.RevokeMCPToken(ctx, "user-1", token.ID, f.now); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.userRevoked = revoked
	f.adminToken = mustIssueToken(t, authStore, "admin-1", "admin-agent", []string{mcpaccess.ScopeServersRead, mcpaccess.ScopeRequestsRead, mcpaccess.ScopeOperationsRead}, 90*24*time.Hour, f.now)
	f.adminServersTok = mustIssueToken(t, authStore, "admin-1", "servers-only", []string{mcpaccess.ScopeServersRead}, 90*24*time.Hour, f.now)
	return f
}

func (f *mcpFixture) rawCall(method, token, body, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/mcp/v1", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	return w
}

func (f *mcpFixture) post(token, body string) *httptest.ResponseRecorder {
	return f.rawCall(http.MethodPost, token, body, "application/json")
}

func rpcBody(t *testing.T, id any, method string, params any) string {
	t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		req["id"] = id
	}
	if params != nil {
		req["params"] = params
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type toolEnvelope struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func decodeRPC(t *testing.T, w *httptest.ResponseRecorder) rpcEnvelope {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", w.Header())
	}
	var env rpcEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode rpc: %v body=%s", err, w.Body.String())
	}
	return env
}

func (f *mcpFixture) listTools(t *testing.T, token string) []map[string]any {
	t.Helper()
	w := f.post(token, rpcBody(t, 1, "tools/list", map[string]any{}))
	env := decodeRPC(t, w)
	if env.Error != nil {
		t.Fatalf("tools/list error: %+v", env.Error)
	}
	var result struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(env.Result, &result); err != nil {
		t.Fatal(err)
	}
	return result.Tools
}

func toolNames(tools []map[string]any) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		name, _ := tool["name"].(string)
		out = append(out, name)
	}
	return out
}

func hasString(list []string, want string) bool {
	for _, value := range list {
		if value == want {
			return true
		}
	}
	return false
}

func (f *mcpFixture) callTool(t *testing.T, token, name string, args any) (*httptest.ResponseRecorder, rpcEnvelope, toolEnvelope, map[string]any) {
	t.Helper()
	params := map[string]any{"name": name}
	if args != nil {
		params["arguments"] = args
	}
	w := f.post(token, rpcBody(t, 2, "tools/call", params))
	env := decodeRPC(t, w)
	if env.Error != nil {
		t.Fatalf("tools/call %s rpc error: %+v", name, env.Error)
	}
	var tr toolEnvelope
	if err := json.Unmarshal(env.Result, &tr); err != nil {
		t.Fatalf("decode tool result: %v body=%s", err, w.Body.String())
	}
	var data map[string]any
	if len(tr.StructuredContent) > 0 {
		if err := json.Unmarshal(tr.StructuredContent, &data); err != nil {
			t.Fatalf("decode structured content: %v raw=%s", err, tr.StructuredContent)
		}
	}
	return w, env, tr, data
}

func toolErrorCode(t *testing.T, data map[string]any) string {
	t.Helper()
	errObj, ok := data["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error object: %+v", data)
	}
	code, _ := errObj["code"].(string)
	return code
}

func (f *mcpFixture) auditText() string {
	f.auditMu.Lock()
	defer f.auditMu.Unlock()
	var out strings.Builder
	for _, ev := range f.audit {
		out.WriteString(ev.ActorID + "|" + ev.Action + "|" + ev.Outcome + "|" + ev.Detail + "\n")
	}
	return out.String()
}

func (f *mcpFixture) rawSQL(query string, args ...any) {
	f.t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.authPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}
