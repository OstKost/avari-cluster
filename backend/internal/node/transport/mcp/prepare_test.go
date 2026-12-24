package mcp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

func TestMCPPrepareCreateProfileValidationIdempotencyAndEvaluation(t *testing.T) {
	f := newMCPFixture(t)

	// Read-only or foreign-role tokens do not see or invoke prepare tools.
	if names := toolNames(f.listTools(t, f.userToken)); hasString(names, "prepare_create_profile") {
		t.Fatalf("read token listed prepare tool: %v", names)
	}
	if names := toolNames(f.listTools(t, f.adminToken)); hasString(names, "prepare_approve_request") {
		t.Fatalf("admin without requests:decide listed prepare tool: %v", names)
	}
	_, _, tr, data := f.callTool(t, f.userToken, "prepare_create_profile", map[string]any{"name": "X", "protocol": "awg", "route": "Direct"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("read token prepare: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "prepare_create_profile", map[string]any{"name": "X", "protocol": "awg", "route": "Direct"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("admin prepare create: %+v %+v", tr, data)
	}

	args := map[string]any{
		"operation_id": "op-mcp-create-1",
		"name":         "MCP Laptop",
		"protocol":     "awg",
		"route":        "Double Hop",
		"server_id":    "node-a",
		"profile_id":   "p-mcp-1",
	}
	_, _, tr, data = f.callTool(t, f.userWriteToken, "prepare_create_profile", args)
	if tr.IsError {
		t.Fatalf("prepare create: %+v %+v", tr, data)
	}
	actionID, _ := data["action_id"].(string)
	if !strings.HasPrefix(actionID, "mcpact-") || data["operation_id"] != "op-mcp-create-1" ||
		data["status"] != "pending" || data["tool"] != "prepare_create_profile" ||
		data["summary"] == "" || data["expires_at"] == "" {
		t.Fatalf("prepare view: %+v", data)
	}
	if strings.Contains(string(tr.StructuredContent), f.userWriteToken) {
		t.Fatal("prepare result leaked raw token")
	}
	// No domain state changed before confirmation.
	if _, err := f.storage.Get(context.Background(), "op-mcp-create-1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("prepare created operation: %v", err)
	}
	_, _, tr, data = f.callTool(t, f.userToken, "list_profiles", nil)
	if tr.IsError || strings.Contains(string(tr.StructuredContent), "p-mcp-1") {
		t.Fatalf("prepare created profile: %+v %+v", tr, data)
	}
	// Pending action is stored with safe non-secret params and bound telegram.
	pending, err := f.accounts.GetMCPPendingAction(context.Background(), actionID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != accounts.MCPPendingStatusPending || pending.ActorID != "user-1" ||
		pending.Tool != "prepare_create_profile" || pending.TargetID != "p-mcp-1" || pending.TelegramUserID != 42 {
		t.Fatalf("stored pending: %+v", pending)
	}
	if strings.Contains(pending.ParamsJSON, f.userWriteToken) || strings.Contains(pending.ResultJSON, f.userWriteToken) {
		t.Fatal("stored pending leaked token")
	}
	if pending.ParamsDigest == "" || len(pending.ParamsDigest) != 64 {
		t.Fatalf("digest=%q", pending.ParamsDigest)
	}
	list, err := f.accounts.ListMCPPendingConfirmations(context.Background(), f.now, 10)
	if err != nil || len(list) != 1 || list[0].ID != actionID || list[0].TelegramUserID != 42 {
		t.Fatalf("confirmation list: %+v %v", list, err)
	}

	// Same operation_id and parameters are idempotent.
	_, _, tr, replay := f.callTool(t, f.userWriteToken, "prepare_create_profile", args)
	if tr.IsError || replay["action_id"] != actionID || replay["operation_id"] != "op-mcp-create-1" {
		t.Fatalf("idempotent prepare: %+v %+v", tr, replay)
	}
	// Different parameters with the same operation_id conflict.
	changed := map[string]any{"operation_id": "op-mcp-create-1", "name": "Other", "protocol": "hy2", "route": "Direct"}
	_, _, tr, data = f.callTool(t, f.userWriteToken, "prepare_create_profile", changed)
	if !tr.IsError || toolErrorCode(t, data) != "conflict" {
		t.Fatalf("operation conflict: %+v %+v", tr, data)
	}

	// Omitted profile_id is deterministic per operation_id.
	genArgs := map[string]any{"operation_id": "op-mcp-gen-1", "name": "Generated", "protocol": "hy2", "route": "Direct"}
	_, _, tr, gen1 := f.callTool(t, f.userWriteToken, "prepare_create_profile", genArgs)
	if tr.IsError {
		t.Fatalf("generated prepare: %+v %+v", tr, gen1)
	}
	genPending, err := f.accounts.GetMCPPendingAction(context.Background(), gen1["action_id"].(string))
	if err != nil || !strings.HasPrefix(genPending.TargetID, "p-mcp-") {
		t.Fatalf("generated profile id: %+v %v", genPending, err)
	}
	_, _, tr, gen2 := f.callTool(t, f.userWriteToken, "prepare_create_profile", genArgs)
	if tr.IsError || gen2["action_id"] != gen1["action_id"] {
		t.Fatalf("generated replay: %+v %+v", tr, gen2)
	}

	// Argument validation: canonical enabled protocol, route, name, ids, strict fields.
	for _, bad := range []map[string]any{
		{"name": "Bad", "protocol": "Hysteria 2", "route": "Direct"},
		{"name": "Bad", "protocol": "VLESS + REALITY", "route": "Direct"},
		{"name": "Bad", "protocol": "vless", "route": "Direct"},
		{"name": "Bad", "protocol": "awg", "route": "Cascade"},
		{"name": "   ", "protocol": "awg", "route": "Direct"},
		{"name": "Bad\nName", "protocol": "awg", "route": "Direct"},
		{"name": "Bad", "protocol": "awg", "route": "Direct", "extra": true},
		{"name": "Bad", "protocol": "awg", "route": "Direct", "operation_id": "bad id!"},
		{"name": "Bad", "protocol": "awg", "route": "Direct", "server_id": "bad id!"},
		{"name": "Bad", "protocol": "awg", "route": "Direct", "server_id": "node-missing"},
	} {
		_, _, tr, data = f.callTool(t, f.userWriteToken, "prepare_create_profile", bad)
		if !tr.IsError || toolErrorCode(t, data) != "invalid_request" {
			t.Fatalf("invalid args %+v accepted: %+v %+v", bad, tr, data)
		}
	}

	// Audit captured tool/prepare events and never stored raw tokens or params.
	audit := f.auditText()
	for _, want := range []string{
		"tool=prepare_create_profile",
		"mcp_tool_call|Error|tool=prepare_create_profile reason=conflict",
		"mcp_tool_call|Denied|tool=prepare_create_profile reason=invalid_arguments",
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{f.userWriteToken, f.userToken} {
		if strings.Contains(audit, secret) {
			t.Fatalf("raw token leaked in audit: %s", audit)
		}
	}
	// Account audit events contain ids/tool only, not profile name or raw params.
	events, err := f.accounts.Audit(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var authAudit strings.Builder
	for _, ev := range events {
		authAudit.WriteString(ev.Action + "|" + ev.Outcome + "|" + ev.Detail + "\n")
	}
	if !strings.Contains(authAudit.String(), "mcp_action_prepare|Allowed|") {
		t.Fatalf("account audit missing prepare: %s", authAudit.String())
	}
	for _, secret := range []string{f.userWriteToken, "MCP Laptop", "Generated"} {
		if strings.Contains(authAudit.String(), secret) {
			t.Fatalf("account audit leaked %q: %s", secret, authAudit.String())
		}
	}
}

func TestMCPPrepareAdminRequestTools(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	decideToken := mustIssueToken(t, f.accounts, "admin-1", "admin-decider", []string{mcpaccess.ScopeRequestsDecide}, 90*24*time.Hour, f.now)
	names := toolNames(f.listTools(t, decideToken))
	if !hasString(names, "prepare_approve_request") || !hasString(names, "prepare_reject_request") {
		t.Fatalf("decide token tools: %v", names)
	}
	if hasString(names, "prepare_create_profile") || hasString(names, "prepare_export_profile") {
		t.Fatalf("admin decide token saw user/export tools: %v", names)
	}
	// User tokens cannot call admin prepare tools.
	_, _, tr, data := f.callTool(t, f.userWriteToken, "prepare_approve_request", map[string]any{"request_id": "reg-1"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("user prepare approve: %+v %+v", tr, data)
	}
	// Approve prepare stores pending without deciding the request.
	_, _, tr, data = f.callTool(t, decideToken, "prepare_approve_request", map[string]any{"request_id": "reg-1", "operation_id": "op-req-approve"})
	if tr.IsError || data["status"] != "pending" || data["operation_id"] != "op-req-approve" ||
		data["tool"] != "prepare_approve_request" || data["summary"] == "" {
		t.Fatalf("prepare approve: %+v %+v", tr, data)
	}
	approveID := data["action_id"].(string)
	if pending, err := f.accounts.GetMCPPendingAction(ctx, approveID); err != nil || pending.Status != accounts.MCPPendingStatusPending || strings.Contains(pending.ParamsJSON, "synthetic") {
		t.Fatalf("stored approve pending: %+v %v", pending, err)
	}
	acc, err := f.accounts.FindByActor(ctx, "reg-1")
	if err != nil || acc.Status != accounts.StatusPending {
		t.Fatalf("prepare approve changed registration state: %+v %v", acc, err)
	}

	// Reject requires a trimmed non-empty reason.
	for _, bad := range []map[string]any{
		{"request_id": "reg-1"},
		{"request_id": "reg-1", "reason": "   "},
		{"request_id": "reg-1", "reason": strings.Repeat("x", 513)},
		{"request_id": "reg-1", "reason": "bad\nreason"},
		{"request_id": "reg-1", "reason": "ok", "extra": true},
		{"request_id": "bad id!", "reason": "ok"},
	} {
		_, _, tr, data = f.callTool(t, decideToken, "prepare_reject_request", bad)
		if !tr.IsError || toolErrorCode(t, data) != "invalid_request" {
			t.Fatalf("invalid reject args %+v accepted: %+v %+v", bad, tr, data)
		}
	}
	_, _, tr, data = f.callTool(t, decideToken, "prepare_reject_request", map[string]any{"request_id": f.resetID, "reason": "  duplicate request  ", "operation_id": "op-req-reject"})
	if tr.IsError || data["status"] != "pending" || data["tool"] != "prepare_reject_request" || !strings.Contains(data["summary"].(string), "duplicate request") {
		t.Fatalf("prepare reject: %+v %+v", tr, data)
	}
	if pending, err := f.accounts.GetMCPPendingAction(ctx, data["action_id"].(string)); err != nil ||
		pending.Status != accounts.MCPPendingStatusPending || !strings.Contains(pending.ParamsJSON, `"reason":"duplicate request"`) {
		t.Fatalf("stored reject pending: %+v %v", pending, err)
	}
	// Unknown requests are not_found.
	_, _, tr, data = f.callTool(t, decideToken, "prepare_approve_request", map[string]any{"request_id": "missing"})
	if !tr.IsError || toolErrorCode(t, data) != "not_found" {
		t.Fatalf("missing request: %+v %+v", tr, data)
	}
	// Idempotent replay and parameter conflict for admin prepare.
	_, _, tr, replay := f.callTool(t, decideToken, "prepare_approve_request", map[string]any{"request_id": "reg-1", "operation_id": "op-req-approve"})
	if tr.IsError || replay["action_id"] != approveID {
		t.Fatalf("admin prepare replay: %+v %+v", tr, replay)
	}
	_, _, tr, data = f.callTool(t, decideToken, "prepare_approve_request", map[string]any{"request_id": f.resetID, "operation_id": "op-req-approve"})
	if !tr.IsError || toolErrorCode(t, data) != "conflict" {
		t.Fatalf("admin prepare conflict: %+v %+v", tr, data)
	}
	// Already-decided requests conflict.
	if _, err := f.accounts.DecideRegistration(ctx, "reg-1", true, "", "admin-1"); err != nil {
		t.Fatal(err)
	}
	_, _, tr, data = f.callTool(t, decideToken, "prepare_approve_request", map[string]any{"request_id": "reg-1", "operation_id": "op-req-after"})
	if !tr.IsError || toolErrorCode(t, data) != "conflict" {
		t.Fatalf("decided request prepare: %+v %+v", tr, data)
	}
	audit := f.auditText()
	if strings.Contains(audit, decideToken) || strings.Contains(audit, "synthetic-password-hash") {
		t.Fatalf("admin prepare audit leaked secret: %s", audit)
	}
}

func TestMCPRateLimitPerTokenAndWindowReset(t *testing.T) {
	f := newMCPFixture(t)
	handler, err := mcptransport.NewHandler(mcptransport.Options{
		Authenticate:       mcptransport.TokenAuthenticator{Store: f.accounts, Now: func() time.Time { return f.now }}.Authenticate,
		Backend:            f.backend,
		RateLimitPerMinute: 2,
		Now:                func() time.Time { return f.now },
		Audit: func(_ context.Context, actorID, action, outcome, detail string) error {
			f.auditMu.Lock()
			f.audit = append(f.audit, auditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
			f.auditMu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	post := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/mcp/v1", strings.NewReader(rpcBody(t, 1, "ping", nil)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	for i := 0; i < 2; i++ {
		if w := post(f.userToken); w.Code != http.StatusOK {
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	blocked := post(f.userToken)
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") != "60" ||
		blocked.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(blocked.Body.String(), `"code":"rate_limited"`) {
		t.Fatalf("rate limit: %d %+v %s", blocked.Code, blocked.Header(), blocked.Body.String())
	}
	if strings.Contains(blocked.Body.String(), f.userToken) || strings.Contains(f.auditText(), f.userToken) {
		t.Fatal("rate limit leaked token")
	}
	if !strings.Contains(f.auditText(), "mcp_tool_call|Denied|reason=rate_limited") {
		t.Fatalf("missing rate limit audit: %s", f.auditText())
	}
	// Another token is unaffected.
	if w := post(f.adminToken); w.Code != http.StatusOK {
		t.Fatalf("other token blocked: %d %s", w.Code, w.Body.String())
	}
	// The next fixed minute window resets the counter.
	f.now = f.now.Add(time.Minute)
	if w := post(f.userToken); w.Code != http.StatusOK {
		t.Fatalf("window did not reset: %d %s", w.Code, w.Body.String())
	}
	// Unauthenticated requests still fail 401 before rate limiting and are not audited as calls.
	req := httptest.NewRequest(http.MethodPost, "/mcp/v1", strings.NewReader(rpcBody(t, 1, "ping", nil)))
	req.Header.Set("Content-Type", "application/json")
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, req)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: %d", bad.Code)
	}
}

func TestMCPPrepareBackendErrorsAreSafe(t *testing.T) {
	f := newMCPFixture(t)
	// Direct backend call with mismatched principal is forbidden.
	_, err := f.backend.PrepareCreateProfile(context.Background(), mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: "t", Scopes: []string{mcpaccess.ScopeProfilesRead}}, mcptransport.PrepareCreateProfileInput{Name: "X", Protocol: "awg", Route: "Direct"})
	if !errors.Is(err, mcptransport.ErrForbidden) {
		t.Fatalf("missing write scope: %v", err)
	}
	// Unavailable dependencies stay safe.
	var nilBackend mcptransport.NodeBackend
	_, err = nilBackend.PrepareCreateProfile(context.Background(), mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: "t", Scopes: []string{mcpaccess.ScopeProfilesWrite}}, mcptransport.PrepareCreateProfileInput{Name: "X", Protocol: "awg", Route: "Direct"})
	if !errors.Is(err, mcptransport.ErrUnavailable) {
		t.Fatalf("nil backend: %v", err)
	}
}
