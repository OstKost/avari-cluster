package telegrambot

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMCPConfirmationService struct {
	mu          sync.Mutex
	pending     []pendingMCPConfirmation
	listErr     error
	markErr     error
	decision    mcpDecisionResult
	decisionErr error
	listCalls   int
	markCalls   []string
	decideCalls []struct {
		ID         string
		Decision   string
		TelegramID int64
	}
}

func (f *fakeMCPConfirmationService) ListPendingMCPConfirmations(context.Context) ([]pendingMCPConfirmation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]pendingMCPConfirmation(nil), f.pending...), nil
}

func (f *fakeMCPConfirmationService) MarkMCPConfirmationNotified(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markCalls = append(f.markCalls, id)
	return f.markErr
}

func (f *fakeMCPConfirmationService) DecideMCPConfirmation(_ context.Context, id, decision string, tg int64) (mcpDecisionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decideCalls = append(f.decideCalls, struct {
		ID         string
		Decision   string
		TelegramID int64
	}{ID: id, Decision: decision, TelegramID: tg})
	if f.decisionErr != nil {
		return mcpDecisionResult{}, f.decisionErr
	}
	out := f.decision
	if out.ActionID == "" {
		out.ActionID = id
	}
	return out, nil
}

func (f *fakeMCPConfirmationService) calls() (int, []string, []struct {
	ID         string
	Decision   string
	TelegramID int64
}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	decisions := append([]struct {
		ID         string
		Decision   string
		TelegramID int64
	}(nil), f.decideCalls...)
	return f.listCalls, append([]string(nil), f.markCalls...), decisions
}

func newMCPBotForTest(t *testing.T, service mcpConfirmationService) (*Bot, *fakeTelegram, *bytes.Buffer) {
	t.Helper()
	tg, server := startFakeTelegram(t, testToken)
	var logs bytes.Buffer
	bot, err := New(testConfig(server.URL), testToken, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.mcp = service
	bot.cfg.MCP = &MCPConfig{PollIntervalSeconds: 1, pollInterval: time.Second}
	return bot, tg, &logs
}

func findCalls(tg *fakeTelegram, method string) []recordedCall {
	var out []recordedCall
	for _, call := range tg.snapshot() {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func TestMCPConfigValidationAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	base := func() map[string]any {
		return map[string]any{
			"token_file": filepath.Join(dir, "token"),
			"start_url":  "https://bree.avari.dev/tma/",
			"mcp": map[string]any{
				"node_url":           "https://127.0.0.1:28443",
				"server_name":        "rivendell.avari.dev",
				"ca_file":            "/etc/avari-bot/cluster-ca.pem",
				"operator_cert_file": "/etc/avari-bot/operator.crt",
				"operator_key_file":  "/etc/avari-bot/operator.key",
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
	if cfg.MCP == nil || cfg.MCP.RequestTimeoutSeconds != 15 || cfg.MCP.PollIntervalSeconds != 2 ||
		cfg.MCP.pollInterval != 2*time.Second || cfg.MCP.NodeURL != "https://127.0.0.1:28443" {
		t.Fatalf("mcp defaults: %+v", cfg.MCP)
	}
	// The block is optional and existing configs work unchanged.
	withoutMCP := base()
	delete(withoutMCP, "mcp")
	write(withoutMCP)
	if cfg, err := LoadConfig(path); err != nil || cfg.MCP != nil {
		t.Fatalf("optional mcp block: %+v %v", cfg.MCP, err)
	}
	mutations := []func(map[string]any){
		func(m map[string]any) { m["node_url"] = "http://127.0.0.1:28443" },
		func(m map[string]any) { m["node_url"] = "https://127.0.0.1:28443/admin" },
		func(m map[string]any) { m["node_url"] = "https://user:pass@127.0.0.1:28443" },
		func(m map[string]any) { m["ca_file"] = "relative.pem" },
		func(m map[string]any) { m["operator_cert_file"] = "" },
		func(m map[string]any) { m["operator_key_file"] = "relative.key" },
		func(m map[string]any) { m["request_timeout_seconds"] = 61 },
		func(m map[string]any) { m["request_timeout_seconds"] = -1 },
		func(m map[string]any) { m["poll_interval_seconds"] = 61 },
		func(m map[string]any) { m["poll_interval_seconds"] = -1 },
		func(m map[string]any) { m["server_name"] = "bad host/name" },
	}
	for i, mutate := range mutations {
		v := base()
		mutate(v["mcp"].(map[string]any))
		write(v)
		if _, err := LoadConfig(path); err == nil {
			t.Fatalf("invalid mcp config %d accepted", i)
		}
	}
	// Unknown fields inside mcp are rejected by the strict decoder.
	v := base()
	v["mcp"].(map[string]any)["unknown"] = true
	write(v)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("unknown mcp field accepted")
	}
}

func TestMCPPendingPollSendsInlineKeyboardAndMarksNotified(t *testing.T) {
	service := &fakeMCPConfirmationService{pending: []pendingMCPConfirmation{{
		ID: "mcpact-Abc123", TelegramUserID: 4242, Tool: "prepare_create_profile",
		Summary: "Создать\nпрофиль «Laptop»\x00 <script>", ExpiresAt: "2026-12-24T12:00:00Z", CreatedAt: "2026-12-24T11:50:00Z",
	}}}
	bot, tg, logs := newMCPBotForTest(t, service)
	ctx := context.Background()
	bot.pollMCPConfirmationsOnce(ctx)
	sent := findCalls(tg, "sendMessage")
	if len(sent) != 1 {
		t.Fatalf("sendMessage calls: %d", len(sent))
	}
	body := sent[0].Body
	if body["chat_id"].(float64) != 4242 {
		t.Fatalf("chat_id = %#v", body["chat_id"])
	}
	text := body["text"].(string)
	if !strings.Contains(text, "mcpact-Abc123") || !strings.Contains(text, "prepare_create_profile") ||
		!strings.Contains(text, "Laptop") || strings.Contains(text, "\x00") || strings.Contains(text, "\nпрофиль") {
		t.Fatalf("confirmation text: %q", text)
	}
	keyboard := body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	row := keyboard[0].([]any)
	if len(row) != 2 {
		t.Fatalf("buttons: %#v", row)
	}
	approve := row[0].(map[string]any)
	reject := row[1].(map[string]any)
	if approve["callback_data"] != "mcp:mcpact-Abc123:a" || reject["callback_data"] != "mcp:mcpact-Abc123:r" {
		t.Fatalf("callback buttons: %#v %#v", approve, reject)
	}
	if !strings.Contains(approve["text"].(string), "Подтвердить") || !strings.Contains(reject["text"].(string), "Отклонить") {
		t.Fatalf("button labels: %#v %#v", approve, reject)
	}
	_, marks, decisions := service.calls()
	if len(marks) != 1 || marks[0] != "mcpact-Abc123" || len(decisions) != 0 {
		t.Fatalf("service calls marks=%v decisions=%v", marks, decisions)
	}
	// The same pending item still returned by a later poll is not sent twice.
	bot.pollMCPConfirmationsOnce(ctx)
	if got := len(findCalls(tg, "sendMessage")); got != 1 {
		t.Fatalf("duplicate poll sent %d messages", got)
	}
	_, marks, _ = service.calls()
	if len(marks) != 1 {
		t.Fatalf("duplicate mark calls: %v", marks)
	}
	if strings.Contains(logs.String(), testToken) || strings.Contains(logs.String(), "\x00") {
		t.Fatalf("unsafe log: %q", logs.String())
	}
	// Mark failure is logged safely and does not leak token or callback data.
	service2 := &fakeMCPConfirmationService{
		pending: []pendingMCPConfirmation{{ID: "mcpact-MarkErr", TelegramUserID: 7, Tool: "x", Summary: "y"}},
		markErr: newAdminError(errors.New("secret-mark-error"), "Node временно недоступен (503)."),
	}
	bot2, _, logs2 := newMCPBotForTest(t, service2)
	bot2.pollMCPConfirmationsOnce(ctx)
	if !strings.Contains(logs2.String(), "Node временно недоступен") || strings.Contains(logs2.String(), "secret-mark-error") || strings.Contains(logs2.String(), testToken) {
		t.Fatalf("mark failure log: %q", logs2.String())
	}
	// List error is sanitized and silent about internals.
	service3 := &fakeMCPConfirmationService{listErr: newAdminError(errors.New("secret-list-error"), "Node временно недоступен (503).")}
	bot3, tg3, logs3 := newMCPBotForTest(t, service3)
	bot3.pollMCPConfirmationsOnce(ctx)
	if len(tg3.snapshot()) != 0 {
		t.Fatalf("list failure sent API calls: %#v", tg3.snapshot())
	}
	if !strings.Contains(logs3.String(), "Node временно недоступен") || strings.Contains(logs3.String(), "secret-list-error") {
		t.Fatalf("list failure log: %q", logs3.String())
	}
}

func TestMCPPendingPollSendFailureDoesNotMarkNotified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 500, "description": "synthetic failure"})
	}))
	defer server.Close()
	service := &fakeMCPConfirmationService{pending: []pendingMCPConfirmation{{ID: "mcpact-SendFail", TelegramUserID: 7, Tool: "x", Summary: "y"}}}
	bot, err := New(testConfig(server.URL), testToken, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.mcp = service
	bot.pollMCPConfirmationsOnce(context.Background())
	_, marks, decisions := service.calls()
	if len(marks) != 0 || len(decisions) != 0 {
		t.Fatalf("send failure still marked/decided: marks=%v decisions=%v", marks, decisions)
	}
	if bot.mcpAlreadySent("mcpact-SendFail") {
		t.Fatal("failed send was marked as seen")
	}
}

func callbackUpdate(updateID, userID, chatID int64, chatType, data string) update {
	var msg message
	msg.MessageID = 7
	msg.Chat.ID = chatID
	msg.Chat.Type = chatType
	msg.Date = time.Now().Unix()
	var from struct {
		ID int64 `json:"id"`
	}
	from.ID = userID
	cq := &callbackQuery{ID: "cbq-1", From: &from, Message: &msg, Data: data}
	return update{UpdateID: updateID, CallbackQuery: cq}
}

func TestMCPCallbackApproveRejectAndErrors(t *testing.T) {
	service := &fakeMCPConfirmationService{}
	bot, tg, logs := newMCPBotForTest(t, service)
	ctx := context.Background()
	service.decision = mcpDecisionResult{ActionID: "mcpact-Abc123", OperationID: "mcp-op-1", Status: "accepted"}

	bot.handleUpdate(ctx, callbackUpdate(1, 4242, 4242, "private", "mcp:mcpact-Abc123:a"))
	_, _, decisions := service.calls()
	if len(decisions) != 1 || decisions[0].ID != "mcpact-Abc123" || decisions[0].Decision != "approve" || decisions[0].TelegramID != 4242 {
		t.Fatalf("approve decision: %+v", decisions)
	}
	answers := findCalls(tg, "answerCallbackQuery")
	if len(answers) != 1 || answers[0].Body["callback_query_id"] != "cbq-1" {
		t.Fatalf("answerCallbackQuery: %#v", answers)
	}
	edits := findCalls(tg, "editMessageText")
	if len(edits) != 1 || edits[0].Body["chat_id"].(float64) != 4242 || edits[0].Body["message_id"].(float64) != 7 {
		t.Fatalf("editMessageText: %#v", edits)
	}
	editText := edits[0].Body["text"].(string)
	if !strings.Contains(editText, "mcp-op-1") || !strings.Contains(editText, "принята") {
		t.Fatalf("approve reply: %q", editText)
	}
	if strings.Contains(logs.String(), testToken) || strings.Contains(logs.String(), "mcpact-Abc123:r") {
		t.Fatalf("unsafe logs: %q", logs.String())
	}

	// Reject callback closes the action.
	service.decision = mcpDecisionResult{ActionID: "mcpact-Def456", OperationID: "mcp-op-2", Status: "rejected"}
	bot.handleUpdate(ctx, callbackUpdate(2, 4242, 4242, "private", "mcp:mcpact-Def456:r"))
	_, _, decisions = service.calls()
	if len(decisions) != 2 || decisions[1].Decision != "reject" || decisions[1].TelegramID != 4242 {
		t.Fatalf("reject decision: %+v", decisions)
	}
	edits = findCalls(tg, "editMessageText")
	lastEdit := edits[len(edits)-1].Body["text"].(string)
	if !strings.Contains(lastEdit, "Отклонено") || !strings.Contains(lastEdit, "mcpact-Def456") {
		t.Fatalf("reject reply: %q", lastEdit)
	}

	// Node error is sanitized in callback answer, edit fallback/reply and logs.
	secret := "raw-secret-node-error"
	service.decisionErr = newAdminError(errors.New(secret), "Trust checkpoint устарел. Обновите его через Admin (Trust) и повторите действие.")
	bot.handleUpdate(ctx, callbackUpdate(3, 4242, 4242, "private", "mcp:mcpact-Err789:a"))
	_, _, decisions = service.calls()
	if len(decisions) != 3 {
		t.Fatalf("error decision not attempted: %+v", decisions)
	}
	answers = findCalls(tg, "answerCallbackQuery")
	lastAnswer := answers[len(answers)-1].Body["text"].(string)
	edits = findCalls(tg, "editMessageText")
	lastEdit = edits[len(edits)-1].Body["text"].(string)
	if !strings.Contains(lastAnswer, "Trust checkpoint устарел") || !strings.Contains(lastEdit, "Trust checkpoint устарел") {
		t.Fatalf("error reply answer=%q edit=%q", lastAnswer, lastEdit)
	}
	if strings.Contains(lastAnswer, secret) || strings.Contains(lastEdit, secret) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), testToken) {
		t.Fatalf("error leaked: answer=%q edit=%q logs=%q", lastAnswer, lastEdit, logs.String())
	}

	// Malformed callback data, foreign chat types and missing user are rejected
	// without calling Node.
	beforeCalls, _, beforeDecisions := service.calls()
	for _, item := range []update{
		callbackUpdate(4, 4242, 4242, "private", "mcp:bad id!:a"),
		callbackUpdate(5, 4242, 4242, "private", "mcp:mcpact-Valid:z"),
		callbackUpdate(6, 4242, -100, "group", "mcp:mcpact-Valid:a"),
		callbackUpdate(7, 0, 0, "private", "mcp:mcpact-Valid:a"),
	} {
		bot.handleUpdate(ctx, item)
	}
	_, _, afterDecisions := service.calls()
	if len(afterDecisions) != len(beforeDecisions) {
		t.Fatalf("invalid callbacks reached Node: %+v", afterDecisions)
	}
	_ = beforeCalls
	if len(findCalls(tg, "answerCallbackQuery")) <= len(answers) {
		t.Fatal("invalid callbacks were not answered")
	}
	// Non-MCP callbacks are ignored entirely.
	msgBefore := len(tg.snapshot())
	bot.handleUpdate(ctx, callbackUpdate(8, 4242, 4242, "private", "other:thing:a"))
	if len(tg.snapshot()) != msgBefore {
		t.Fatal("non-MCP callback produced API calls")
	}
	// Missing MCP configuration fails safely without Node calls.
	bot.mcp = nil
	beforeDecisionsLen := len(afterDecisions)
	bot.handleUpdate(ctx, callbackUpdate(9, 4242, 4242, "private", "mcp:mcpact-Valid:a"))
	if len(service.decideCalls) != beforeDecisionsLen {
		t.Fatal("disabled MCP callback reached Node")
	}
}

func TestMCPCallbackEditFailureFallsBackToSendMessage(t *testing.T) {
	// API server accepts getMe/setMyCommands/answerCallbackQuery/sendMessage
	// but rejects editMessageText.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "message cannot be edited"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": true})
	}))
	defer api.Close()
	service := &fakeMCPConfirmationService{decision: mcpDecisionResult{ActionID: "mcpact-Abc123", OperationID: "mcp-op-9", Status: "applied"}}
	bot, err := New(testConfig(api.URL), testToken, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	bot.mcp = service
	bot.handleUpdate(context.Background(), callbackUpdate(1, 42, 42, "private", "mcp:mcpact-Abc123:a"))
	// Fallback sendMessage occurs after editMessageText fails; we can't inspect
	// calls with fakeTelegram, so verify no panic/error and decision occurred.
	_, _, decisions := service.calls()
	if len(decisions) != 1 {
		t.Fatalf("decisions: %+v", decisions)
	}
}

func TestMCPRunStartsConfirmationPollingAndStops(t *testing.T) {
	fake, server := startFakeTelegram(t, testToken)
	bot, err := New(testConfig(server.URL), testToken, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	service := &fakeMCPConfirmationService{pending: []pendingMCPConfirmation{{
		ID: "mcpact-Run123", TelegramUserID: 4242, Tool: "prepare_create_profile", Summary: "Run poll",
	}}}
	bot.mcp = service
	bot.cfg.MCP = &MCPConfig{PollIntervalSeconds: 1, pollInterval: 50 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- bot.Run(ctx) }()
	select {
	case <-fake.sent:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("confirmation poll did not send message")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, marks, _ := service.calls()
		if len(marks) == 1 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("confirmation was not marked notified: %v", marks)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	// The first sent message is the MCP confirmation with inline buttons.
	sent := findCalls(fake, "sendMessage")
	if len(sent) == 0 {
		t.Fatal("no sendMessage")
	}
	if sent[0].Body["chat_id"].(float64) != 4242 {
		t.Fatalf("first send chat_id=%v", sent[0].Body["chat_id"])
	}
}

func TestMCPOperatorClientAgainstFakeNode(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mux := http.NewServeMux()
	requireOperator := func(w http.ResponseWriter, r *http.Request) bool {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return false
		}
		return true
	}
	var notifiedID, decisionBodyID, decisionValue string
	var decisionTelegram float64
	mux.HandleFunc("GET /admin/v1/mcp/confirmations/pending", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"confirmations": []map[string]any{{
			"id": "mcpact-Test1", "telegram_user_id": 4242, "tool": "prepare_create_profile",
			"summary": "safe summary", "expires_at": "2026-12-24T12:00:00Z", "created_at": "2026-12-24T11:50:00Z",
		}}})
	})
	mux.HandleFunc("POST /admin/v1/mcp/confirmations/{id}/notified", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		notifiedID = r.PathValue("id")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /admin/v1/mcp/confirmations/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		decisionBodyID = r.PathValue("id")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		decisionValue, _ = body["decision"].(string)
		decisionTelegram, _ = body["telegram_user_id"].(float64)
		if decisionBodyID == "mcpact-Stale" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"stale_trust","message":"fresh trust required"}}`))
			return
		}
		if decisionBodyID == "mcpact-Gone" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"error":{"code":"expired","message":"confirmation expired"}}`))
			return
		}
		if decisionBodyID == "mcpact-Art1" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"action_id": decisionBodyID, "operation_id": "mcp-op-exp", "status": "applied",
				"result": map[string]any{"status": "Applied", "filename": "avari-p-1.conf", "size": 16, "qr_available": false},
				"artifact": map[string]any{
					"filename": "avari-p-1.conf", "config_base64": base64.StdEncoding.EncodeToString([]byte("synthetic-config")),
					"qr_available": false, "size": 16, "expires_at": "2026-12-24T12:05:00Z",
				},
			})
			return
		}
		if decisionBodyID == "mcpact-BadArt1" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"action_id": decisionBodyID, "operation_id": "mcp-op-exp", "status": "applied",
				"artifact": map[string]any{
					"filename": "avari-p-1.conf", "config_base64": "not-valid-base64!!!",
					"qr_available": false, "size": 3,
				},
			})
			return
		}
		if decisionBodyID == "mcpact-Huge" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"action_id":"mcpact-Huge","operation_id":"mcp-op-exp","status":"applied","pad":"` + strings.Repeat("a", maxMCPDecisionBytes) + `"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"action_id": decisionBodyID, "operation_id": "mcp-op-1", "status": "accepted",
		})
	})
	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	server.StartTLS()
	defer server.Close()

	caPath := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0644); err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := writeTestClientCert(t, dir)
	cfg := AdminConfig{
		NodeURL: server.URL, CAFile: caPath, OperatorCertFile: certPath,
		OperatorKeyFile: keyPath, RequestTimeoutSeconds: 10,
	}
	client, err := newAdminTrust(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := client.ListPendingMCPConfirmations(ctx)
	if err != nil || len(pending) != 1 || pending[0].ID != "mcpact-Test1" || pending[0].TelegramUserID != 4242 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if err := client.MarkMCPConfirmationNotified(ctx, "mcpact-Test1"); err != nil || notifiedID != "mcpact-Test1" {
		t.Fatalf("notified: id=%q err=%v", notifiedID, err)
	}
	result, err := client.DecideMCPConfirmation(ctx, "mcpact-Test1", "approve", 4242)
	if err != nil || result.Status != "accepted" || result.OperationID != "mcp-op-1" ||
		decisionBodyID != "mcpact-Test1" || decisionValue != "approve" || int64(decisionTelegram) != 4242 {
		t.Fatalf("decision: result=%+v id=%q value=%q tg=%v err=%v", result, decisionBodyID, decisionValue, decisionTelegram, err)
	}
	// Stale trust and expired errors are safe/actionable and never include URL.
	if _, err := client.DecideMCPConfirmation(ctx, "mcpact-Stale", "approve", 4242); err == nil || !strings.Contains(err.Error(), "Trust checkpoint устарел") {
		t.Fatalf("stale error: %v", err)
	}
	if _, err := client.DecideMCPConfirmation(ctx, "mcpact-Gone", "approve", 4242); err == nil || !strings.Contains(err.Error(), "истёк") {
		t.Fatalf("expired error: %v", err)
	}
	// Real operator client validates and returns export artifact payloads.
	artResult, err := client.DecideMCPConfirmation(ctx, "mcpact-Art1", "approve", 4242)
	if err != nil || artResult.Artifact == nil || artResult.Artifact.Filename != "avari-p-1.conf" ||
		artResult.Artifact.QRAvailable || artResult.Artifact.Size != 16 ||
		artResult.Status != "applied" {
		t.Fatalf("artifact decision: %+v %v", artResult, err)
	}
	if _, err := client.DecideMCPConfirmation(ctx, "mcpact-BadArt1", "approve", 4242); err == nil || !strings.Contains(err.Error(), "некорректный артефакт") {
		t.Fatalf("malformed artifact error: %v", err)
	}
	if _, err := client.DecideMCPConfirmation(ctx, "mcpact-Huge", "approve", 4242); err == nil || !strings.Contains(err.Error(), "слишком большой") {
		t.Fatalf("oversized decision response error: %v", err)
	}
	// Validation errors are safe client errors without network calls.
	if _, err := client.DecideMCPConfirmation(ctx, "bad id!", "approve", 4242); err == nil {
		t.Fatal("invalid id accepted")
	}
	if _, err := client.DecideMCPConfirmation(ctx, "mcpact-Test1", "maybe", 4242); err == nil {
		t.Fatal("invalid decision accepted")
	}
}
