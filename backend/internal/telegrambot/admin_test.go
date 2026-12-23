package telegrambot

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/go-jose/go-jose/v4"
)

type adminDecisionCall struct {
	ID       string
	Decision string
	Reason   string
	Actor    string
}

type fakeTrustAdmin struct {
	mu           sync.Mutex
	status       trustStatus
	statusErr    error
	refresh      trustRefreshResult
	refreshErr   error
	refreshErrOn int
	statusCalls  int
	refreshCalls int
	requests     []registrationRequest
	listErr      error
	listCalls    int
	decision     registrationRequest
	decisionErr  error
	decideCalls  int
	lastDecision adminDecisionCall
}

func (f *fakeTrustAdmin) Status(context.Context) (trustStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	return f.status, f.statusErr
}

func (f *fakeTrustAdmin) Refresh(context.Context) (trustRefreshResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshCalls++
	if f.refreshErr != nil && (f.refreshErrOn == 0 || f.refreshCalls == f.refreshErrOn) {
		return trustRefreshResult{}, f.refreshErr
	}
	return f.refresh, nil
}

func (f *fakeTrustAdmin) ListRegistrations(context.Context) ([]registrationRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]registrationRequest(nil), f.requests...), nil
}

func (f *fakeTrustAdmin) DecideRegistration(_ context.Context, requestID, decision, reason, actor string) (registrationRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decideCalls++
	f.lastDecision = adminDecisionCall{ID: requestID, Decision: decision, Reason: reason, Actor: actor}
	if f.decisionErr != nil {
		return registrationRequest{}, f.decisionErr
	}
	if f.decision.ID != "" {
		return f.decision, nil
	}
	for _, item := range f.requests {
		if item.ID == requestID {
			item.Status = "Approved"
			if decision == "reject" {
				item.Status = "Rejected"
			}
			item.DecidedBy = actor
			item.Reason = reason
			return item, nil
		}
	}
	return registrationRequest{ID: requestID, Status: "Approved"}, nil
}

func (f *fakeTrustAdmin) calls() (statusCalls, refreshCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusCalls, f.refreshCalls
}

func (f *fakeTrustAdmin) registrationCalls() (listCalls, decideCalls int, last adminDecisionCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listCalls, f.decideCalls, f.lastDecision
}

func adminTestBot(t *testing.T, fake *fakeTrustAdmin) (*Bot, *fakeTelegram) {
	t.Helper()
	tg, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.cfg.Admin = &AdminConfig{
		AllowedUserIDs:       []int64{1001},
		Cluster:              "lab",
		NodeID:               "node-a",
		CheckpointTTLSeconds: 300,
	}
	bot.admin = fake
	return bot, tg
}

func adminMessage(chatID, userID int64, chatType, text string) update {
	return update{Message: &message{
		MessageID: 1,
		Date:      time.Now().Unix(),
		Text:      text,
		Chat: struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}{ID: chatID, Type: chatType},
		From: &struct {
			ID int64 `json:"id"`
		}{ID: userID},
	}}
}

func lastSentMessage(t *testing.T, tg *fakeTelegram) map[string]any {
	t.Helper()
	calls := tg.snapshot()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == "sendMessage" {
			return calls[i].Body
		}
	}
	t.Fatal("sendMessage was not called")
	return nil
}

func TestAdminTrustCommandsRequireAllowedPrivateAdmin(t *testing.T) {
	fake := &fakeTrustAdmin{
		status: trustStatus{Fresh: true},
		refresh: trustRefreshResult{
			Cluster: "lab", NodeID: "node-a", Events: 7, ExpiresAt: time.Unix(1700000300, 0).UTC(), TTL: 5 * time.Minute,
		},
	}
	bot, tg := adminTestBot(t, fake)
	ctx := context.Background()

	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/trust"))
	msg := lastSentMessage(t, tg)
	if !strings.Contains(msg["text"].(string), "fresh") {
		t.Fatalf("status reply = %q", msg["text"])
	}
	statusCalls, refreshCalls := fake.calls()
	if statusCalls != 1 || refreshCalls != 0 {
		t.Fatalf("calls after /trust = %d/%d", statusCalls, refreshCalls)
	}

	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/trust_refresh@avari_test_bot"))
	msg = lastSentMessage(t, tg)
	text := msg["text"].(string)
	if !strings.Contains(text, "обновлён") || !strings.Contains(text, "7") || !strings.Contains(text, "5m0s") {
		t.Fatalf("refresh reply = %q", text)
	}
	statusCalls, refreshCalls = fake.calls()
	if statusCalls != 1 || refreshCalls != 1 {
		t.Fatalf("calls after /trust_refresh = %d/%d", statusCalls, refreshCalls)
	}

	// A non-admin private chat gets a rejection and cannot trigger the Node.
	bot.handleUpdate(ctx, adminMessage(2002, 2002, "private", "/trust_refresh"))
	msg = lastSentMessage(t, tg)
	if !strings.Contains(msg["text"].(string), "только администратору") {
		t.Fatalf("non-admin reply = %q", msg["text"])
	}
	statusCalls, refreshCalls = fake.calls()
	if statusCalls != 1 || refreshCalls != 1 {
		t.Fatalf("non-admin triggered admin calls: %d/%d", statusCalls, refreshCalls)
	}

	// Even the allowed admin cannot run admin commands from a group chat.
	before := len(tg.snapshot())
	bot.handleUpdate(ctx, adminMessage(-500, 1001, "group", "/trust_refresh"))
	if got := len(tg.snapshot()); got != before {
		t.Fatalf("group admin command sent %d unexpected messages", got-before)
	}
	statusCalls, refreshCalls = fake.calls()
	if statusCalls != 1 || refreshCalls != 1 {
		t.Fatalf("group command triggered admin calls: %d/%d", statusCalls, refreshCalls)
	}
}

func TestAdminRegistrationCommands(t *testing.T) {
	fake := &fakeTrustAdmin{
		refresh: trustRefreshResult{
			Cluster: "lab", NodeID: "node-a", Events: 9, ExpiresAt: time.Unix(1700000300, 0).UTC(), TTL: 5 * time.Minute,
		},
		requests: []registrationRequest{
			{ID: "reg-Alpha123", Subject: "Alice", Username: "alice", Name: "Alice Example", Kind: "registration", Status: "New", CreatedAt: "2026-12-23T10:00:00Z", RequestedRole: "user"},
			{ID: "reg-dup111", Subject: "Dup One", Username: "dup1", Kind: "registration", Status: "New", CreatedAt: "2026-12-23T10:01:00Z", RequestedRole: "user"},
			{ID: "reg-dup222", Subject: "Dup Two", Username: "dup2", Kind: "registration", Status: "New", CreatedAt: "2026-12-23T10:02:00Z", RequestedRole: "user"},
			{ID: "reg-Done999", Subject: "Done", Username: "done", Kind: "registration", Status: "Approved", CreatedAt: "2026-12-23T09:00:00Z", RequestedRole: "user"},
		},
	}
	bot, tg := adminTestBot(t, fake)
	ctx := context.Background()

	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/requests"))
	text := lastSentMessage(t, tg)["text"].(string)
	if !strings.Contains(text, "ожидают 3") || !strings.Contains(text, "alice") || !strings.Contains(text, "reg-Alpha123") || strings.Contains(text, "Done") || strings.Contains(text, "reg-Done999") {
		t.Fatalf("requests reply = %q", text)
	}

	// Approve via unique case-insensitive prefix; refresh before and after.
	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/approve REG-ALPH"))
	text = lastSentMessage(t, tg)["text"].(string)
	if !strings.Contains(text, "одобрена") || !strings.Contains(text, "alice") || !strings.Contains(text, "Trust checkpoint обновлён") || !strings.Contains(text, "9") {
		t.Fatalf("approve reply = %q", text)
	}
	statusCalls, refreshCalls := fake.calls()
	listCalls, decideCalls, last := fake.registrationCalls()
	if statusCalls != 0 || refreshCalls != 2 || listCalls != 2 || decideCalls != 1 {
		t.Fatalf("calls after approve status=%d refresh=%d list=%d decide=%d", statusCalls, refreshCalls, listCalls, decideCalls)
	}
	if last.ID != "reg-Alpha123" || last.Decision != "approve" || last.Reason != "" || last.Actor != "telegram:1001" {
		t.Fatalf("approve decision call = %+v", last)
	}

	// Reject requires a reason, refreshes trust once, and preserves the reason.
	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/reject reg-dup1 spam and abuse"))
	text = lastSentMessage(t, tg)["text"].(string)
	if !strings.Contains(text, "отклонена") || !strings.Contains(text, "dup1") || !strings.Contains(text, "spam and abuse") {
		t.Fatalf("reject reply = %q", text)
	}
	_, refreshCalls = fake.calls()
	listCalls, decideCalls, last = fake.registrationCalls()
	if refreshCalls != 3 || listCalls != 3 || decideCalls != 2 {
		t.Fatalf("calls after reject refresh=%d list=%d decide=%d", refreshCalls, listCalls, decideCalls)
	}
	if last.ID != "reg-dup111" || last.Decision != "reject" || last.Reason != "spam and abuse" || last.Actor != "telegram:1001" {
		t.Fatalf("reject decision call = %+v", last)
	}

	// Missing reason and ambiguous prefixes fail before Node refresh/decision.
	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/reject reg-dup222"))
	if text = lastSentMessage(t, tg)["text"].(string); !strings.Contains(text, "Использование: /reject") {
		t.Fatalf("reject usage reply = %q", text)
	}
	bot.handleUpdate(ctx, adminMessage(1001, 1001, "private", "/approve reg-dup"))
	if text = lastSentMessage(t, tg)["text"].(string); !strings.Contains(text, "несколько заявок") || !strings.Contains(text, "reg-dup111") {
		t.Fatalf("ambiguous reply = %q", text)
	}
	_, refreshCalls = fake.calls()
	_, decideCalls, _ = fake.registrationCalls()
	if refreshCalls != 3 || decideCalls != 2 {
		t.Fatalf("invalid command triggered admin action: refresh=%d decide=%d", refreshCalls, decideCalls)
	}

	// Non-admin private chat is rejected and group chat is ignored.
	beforeList, beforeDecide, _ := fake.registrationCalls()
	bot.handleUpdate(ctx, adminMessage(2002, 2002, "private", "/requests"))
	if text = lastSentMessage(t, tg)["text"].(string); !strings.Contains(text, "только администратору") {
		t.Fatalf("non-admin requests reply = %q", text)
	}
	before := len(tg.snapshot())
	bot.handleUpdate(ctx, adminMessage(-500, 1001, "group", "/approve reg-Alpha123"))
	if got := len(tg.snapshot()); got != before {
		t.Fatalf("group approve sent %d unexpected messages", got-before)
	}
	afterList, afterDecide, _ := fake.registrationCalls()
	if afterList != beforeList || afterDecide != beforeDecide {
		t.Fatalf("unauthorized registration command reached admin service: list %d->%d decide %d->%d", beforeList, afterList, beforeDecide, afterDecide)
	}
}

func TestAdminApproveRefreshFailureReportsPartialSuccess(t *testing.T) {
	secret := "secret-refresh-after-approve"
	fake := &fakeTrustAdmin{
		refresh:      trustRefreshResult{Cluster: "lab", NodeID: "node-a", Events: 4, ExpiresAt: time.Unix(1700000300, 0).UTC(), TTL: 5 * time.Minute},
		refreshErr:   errors.New(secret),
		refreshErrOn: 2,
		requests: []registrationRequest{{
			ID: "reg-One123", Username: "one", Status: "New", Kind: "registration", RequestedRole: "user",
		}},
	}
	tg, server := startFakeTelegram(t, testToken)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.cfg.Admin = &AdminConfig{AllowedUserIDs: []int64{1001}, Cluster: "lab", NodeID: "node-a", CheckpointTTLSeconds: 300}
	bot.admin = fake
	bot.handleUpdate(context.Background(), adminMessage(1001, 1001, "private", "/approve reg-One123"))
	text := lastSentMessage(t, tg)["text"].(string)
	if !strings.Contains(text, "одобрена") || !strings.Contains(text, "не обновлён автоматически") || !strings.Contains(text, "/trust_refresh") {
		t.Fatalf("partial approve reply = %q", text)
	}
	if strings.Contains(text, secret) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), testToken) {
		t.Fatalf("secret leaked: text=%q logs=%q", text, logs.String())
	}
	_, refreshCalls := fake.calls()
	_, decideCalls, _ := fake.registrationCalls()
	if refreshCalls != 2 || decideCalls != 1 {
		t.Fatalf("partial approve calls refresh=%d decide=%d", refreshCalls, decideCalls)
	}
}

func TestAdminCommandsIgnoredWhenAdminNotConfigured(t *testing.T) {
	fake := &fakeTrustAdmin{status: trustStatus{Fresh: true}}
	bot, tg := adminTestBot(t, fake)
	bot.cfg.Admin = nil
	bot.handleUpdate(context.Background(), adminMessage(1001, 1001, "private", "/trust"))
	bot.handleUpdate(context.Background(), adminMessage(1001, 1001, "private", "/trust_refresh"))
	if calls := tg.snapshot(); len(calls) != 0 {
		t.Fatalf("unexpected calls when admin is disabled: %#v", calls)
	}
	if s, r := fake.calls(); s != 0 || r != 0 {
		t.Fatalf("admin service called when disabled: %d/%d", s, r)
	}
}

func TestAdminErrorsDoNotLeakSecrets(t *testing.T) {
	secret := "super-secret-authority-material"
	fake := &fakeTrustAdmin{refreshErr: errors.New(secret)}
	tg, server := startFakeTelegram(t, testToken)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.cfg.Admin = &AdminConfig{AllowedUserIDs: []int64{1001}, Cluster: "lab", NodeID: "node-a", CheckpointTTLSeconds: 300}
	bot.admin = fake
	bot.handleUpdate(context.Background(), adminMessage(1001, 1001, "private", "/trust_refresh"))
	msg := lastSentMessage(t, tg)
	text := msg["text"].(string)
	if strings.Contains(text, secret) || strings.Contains(logs.String(), secret) {
		t.Fatalf("secret leaked: text=%q logs=%q", text, logs.String())
	}
	if !strings.Contains(text, "операция не выполнена") {
		t.Fatalf("unexpected error reply = %q", text)
	}
	if strings.Contains(logs.String(), testToken) {
		t.Fatal("bot token leaked to logs")
	}
}

func TestAdminScopedCommandsAreRegistered(t *testing.T) {
	tg, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot.cfg.Admin = &AdminConfig{AllowedUserIDs: []int64{1001, 1002}}
	bot.setAdminCommands(context.Background())
	var scoped []map[string]any
	for _, call := range tg.snapshot() {
		if call.Method != "setMyCommands" {
			continue
		}
		if _, ok := call.Body["scope"]; ok {
			scoped = append(scoped, call.Body)
		}
	}
	if len(scoped) != 2 {
		t.Fatalf("scoped setMyCommands calls = %d", len(scoped))
	}
	for _, body := range scoped {
		raw, _ := json.Marshal(body["commands"])
		for _, command := range []string{"trust_refresh", "trust", "requests", "approve", "reject"} {
			if !strings.Contains(string(raw), `"`+command+`"`) {
				t.Fatalf("admin command list missing %s: %s", command, raw)
			}
		}
	}
}

func TestLoadConfigAdminValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	base := func() map[string]any {
		return map[string]any{
			"token_file": filepath.Join(dir, "token"),
			"start_url":  "https://bree.avari.dev/tma/",
			"admin": map[string]any{
				"allowed_user_ids":   []int{1001},
				"node_url":           "https://127.0.0.1:28443",
				"server_name":        "rivendell.avari.dev",
				"cluster":            "avari-prod",
				"node_id":            "rivendell",
				"ca_file":            "/etc/avari-bot/cluster-ca.pem",
				"operator_cert_file": "/etc/avari-bot/operator.crt",
				"operator_key_file":  "/etc/avari-bot/operator.key",
				"authority_key_file": "/etc/avari-bot/authority.key",
				"issuer_db_file":     "/var/lib/avari-bot/issuer.db",
			},
		}
	}
	write := func(v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(base())
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Admin == nil || cfg.Admin.CheckpointTTLSeconds != 300 || cfg.Admin.RequestTimeoutSeconds != 15 {
		t.Fatalf("admin defaults = %+v", cfg.Admin)
	}

	mutations := []func(map[string]any){
		func(m map[string]any) { m["allowed_user_ids"] = []int{} },
		func(m map[string]any) { m["allowed_user_ids"] = []int{1001, 1001} },
		func(m map[string]any) { m["node_url"] = "http://127.0.0.1:28443" },
		func(m map[string]any) { m["node_url"] = "https://127.0.0.1:28443/admin" },
		func(m map[string]any) { m["cluster"] = "bad cluster" },
		func(m map[string]any) { m["authority_key_file"] = "relative.key" },
		func(m map[string]any) { m["checkpoint_ttl_seconds"] = 301 },
		func(m map[string]any) { m["request_timeout_seconds"] = 61 },
	}
	for i, mutate := range mutations {
		v := base()
		mutate(v["admin"].(map[string]any))
		write(v)
		if _, err := LoadConfig(path); err == nil {
			t.Fatalf("invalid admin config %d was accepted", i)
		}
	}
}

func TestPrivateKeyFilePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "authority.key")
	if err := os.WriteFile(path, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := validatePrivateFile(path, "authority key"); err == nil {
		t.Fatal("group/world-readable private key accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validatePrivateFile(path, "authority key"); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "authority-link.key")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := validatePrivateFile(link, "authority key"); err == nil {
		t.Fatal("symlink private key accepted")
	}
}

func TestAdminTrustRefreshAgainstFakeNode(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	_, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootPub := rootPriv.Public().(ed25519.PublicKey)
	rootDER, err := x509.MarshalPKCS8PrivateKey(rootPriv)
	if err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(dir, "authority.key")
	if err := os.WriteFile(rootPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rootDER}), 0600); err != nil {
		t.Fatal(err)
	}

	const cluster = "lab"
	const nodeID = "node-a"
	issuerDB := filepath.Join(dir, "issuer.db")
	if err := trust.InitMembershipIssuer(issuerDB, cluster, rootPub); err != nil {
		t.Fatal(err)
	}
	issuerReg, err := trust.OpenMembershipIssuer(issuerDB, cluster, rootPub)
	if err != nil {
		t.Fatal(err)
	}
	nodeDB := filepath.Join(dir, "node.db")
	nodeReg, err := trust.OpenRegistry(nodeDB, cluster, rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer nodeReg.Close()

	tlsPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	resultPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(tlsPub)
	if err != nil {
		t.Fatal(err)
	}
	enroll := signTestJWS(t, rootPriv, "avari-node-event-v1", []any{
		"avari-node-event-v1", cluster, nodeID, uint64(1), "enroll", spki, []byte(resultPub),
	})
	for _, reg := range []*trust.SignedRegistry{issuerReg, nodeReg} {
		if err := reg.ApplyMembership(ctx, enroll); err != nil {
			t.Fatal(err)
		}
	}
	if err := trust.IssueRegistrationBaselineGrants(ctx, nodeReg, rootPriv, cluster, "actor-1", time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := issuerReg.Close(); err != nil {
		t.Fatal(err)
	}
	grantEvents, err := nodeReg.GrantHistory(ctx)
	if err != nil || len(grantEvents) == 0 {
		t.Fatalf("node grants: %d %v", len(grantEvents), err)
	}
	freshness, err := trust.NewFreshness(nodeReg, nodeID, 5*time.Minute, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	requireOperator := func(w http.ResponseWriter, r *http.Request) bool {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /admin/v1/trust/grants/export", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(grantEvents)
	})
	mux.HandleFunc("GET /admin/v1/trust/challenge", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		fmt.Fprintln(w, freshness.Challenge())
	})
	mux.HandleFunc("POST /admin/v1/trust/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		if r.Header.Get("Content-Type") != "application/jose" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 65537))
		if err := freshness.Accept(ctx, strings.TrimSpace(string(raw))); err != nil {
			if errors.Is(err, trust.ErrStale) {
				w.WriteHeader(http.StatusConflict)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /ready/trust", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		if freshness.RequireFresh(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var listedCalls, decisionCalls int
	var decisionBody map[string]any
	mux.HandleFunc("GET /admin/v1/registrations", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		listedCalls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"requests": []map[string]any{{
			"id": "reg-Test123", "subject": "Test User", "username": "tester", "name": "Test User",
			"kind": "registration", "status": "New", "created_at": "2026-12-23T10:00:00Z", "requested_role": "user",
		}}})
	})
	mux.HandleFunc("POST /admin/v1/registrations/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		decisionCalls++
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&decisionBody); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.PathValue("id") == "reg-Stale1" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"stale_trust","message":"fresh trust required"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"request": map[string]any{
			"id": r.PathValue("id"), "subject": "Test User", "username": "tester", "name": "Test User",
			"kind": "registration", "status": "Approved", "created_at": "2026-12-23T10:00:00Z",
			"decided_by": decisionBody["actor"], "requested_role": "user",
		}})
	})
	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	server.StartTLS()
	defer server.Close()

	caPath := filepath.Join(dir, "ca.pem")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(caPath, caPEM, 0644); err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := writeTestClientCert(t, dir)

	cfg := AdminConfig{
		AllowedUserIDs:        []int64{1001},
		NodeURL:               server.URL,
		Cluster:               cluster,
		NodeID:                nodeID,
		CAFile:                caPath,
		OperatorCertFile:      certPath,
		OperatorKeyFile:       keyPath,
		AuthorityKeyFile:      rootPath,
		IssuerDBFile:          issuerDB,
		CheckpointTTLSeconds:  300,
		RequestTimeoutSeconds: 10,
	}
	if err := cfg.normalize(); err != nil {
		t.Fatal(err)
	}
	admin, err := newAdminTrust(cfg)
	if err != nil {
		t.Fatal(err)
	}
	status, err := admin.Status(ctx)
	if err != nil || status.Fresh {
		t.Fatalf("initial status = %+v, %v", status, err)
	}
	result, err := admin.Refresh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Events != len(grantEvents) || result.Cluster != cluster || result.NodeID != nodeID || !result.ExpiresAt.After(time.Now()) {
		t.Fatalf("refresh result = %+v", result)
	}
	status, err = admin.Status(ctx)
	if err != nil || !status.Fresh {
		t.Fatalf("status after refresh = %+v, %v", status, err)
	}
	// Repeating the refresh is idempotent and obtains a fresh one-time challenge.
	result2, err := admin.Refresh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result2.Events != len(grantEvents) {
		t.Fatalf("repeated refresh events = %d", result2.Events)
	}
	if fresh, _, count, err := freshness.Status(ctx); err != nil || !fresh || count < 1 {
		t.Fatalf("node freshness = %t %d %v", fresh, count, err)
	}
	requests, err := admin.ListRegistrations(ctx)
	if err != nil || listedCalls != 1 || len(requests) != 1 || requests[0].ID != "reg-Test123" || requests[0].Status != "New" {
		t.Fatalf("admin list registrations = %+v calls=%d err=%v", requests, listedCalls, err)
	}
	decided, err := admin.DecideRegistration(ctx, "reg-Test123", "approve", "", "telegram:1001")
	if err != nil || decisionCalls != 1 || decided.Status != "Approved" || decided.DecidedBy != "telegram:1001" {
		t.Fatalf("admin decision = %+v calls=%d err=%v", decided, decisionCalls, err)
	}
	if decisionBody["decision"] != "approve" || decisionBody["actor"] != "telegram:1001" {
		t.Fatalf("admin decision body = %#v", decisionBody)
	}
	if _, ok := decisionBody["reason"]; ok {
		t.Fatalf("empty approve reason should be omitted: %#v", decisionBody)
	}
	// Node-side stale trust is mapped to a safe actionable admin error.
	if _, err := admin.DecideRegistration(ctx, "reg-Stale1", "reject", "synthetic reject", "telegram:1001"); err == nil || !strings.Contains(err.Error(), "/trust_refresh") {
		t.Fatalf("stale decision error = %v", err)
	}
	if decisionBody["reason"] != "synthetic reject" {
		t.Fatalf("reject decision body = %#v", decisionBody)
	}
}

func signTestJWS(t *testing.T, key ed25519.PrivateKey, typ string, fields []any) string {
	t.Helper()
	payload, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func writeTestClientCert(t *testing.T, dir string) (string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "operator.crt")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "operator.key")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}
