package httpapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type fakeMCPExportGate struct {
	mu       sync.Mutex
	config   []byte
	err      error
	calls    int
	onExport func()
}

func (g *fakeMCPExportGate) Export(_ context.Context, _ profiles.Profile) ([]byte, error) {
	g.mu.Lock()
	g.calls++
	config := append([]byte(nil), g.config...)
	err := g.err
	hook := g.onExport
	g.mu.Unlock()
	if hook != nil {
		hook()
	}
	if err != nil {
		return nil, err
	}
	return config, nil
}

func (g *fakeMCPExportGate) set(config []byte, err error) {
	g.mu.Lock()
	g.config = append([]byte(nil), config...)
	g.err = err
	g.onExport = nil
	g.mu.Unlock()
}

func (g *fakeMCPExportGate) setHook(hook func()) {
	g.mu.Lock()
	g.onExport = hook
	g.mu.Unlock()
}

func (g *fakeMCPExportGate) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

type mcpConfirmationFixture struct {
	t               *testing.T
	f               *authFixture
	adminStore      *admin.Store
	backend         *mcptransport.NodeBackend
	userToken       accounts.IssuedMCPToken
	userExportToken accounts.IssuedMCPToken
	adminToken      accounts.IssuedMCPToken
	artifacts       *mcpaccess.ExportArtifactStore
	exportGate      *fakeMCPExportGate
	allowFresh      bool
	allowOperator   bool
}

func newMCPConfirmationFixture(t *testing.T) *mcpConfirmationFixture {
	t.Helper()
	f, adminStore, reg, fresh, _, registry := newAdminHTTPFixture(t)
	ctx := context.Background()
	if err := f.store.BindTelegram(ctx, "admin-1", 77); err != nil {
		t.Fatal(err)
	}
	userToken, err := f.store.IssueMCPToken(ctx, "user-1", "mcp-user", []string{mcpaccess.ScopeProfilesWrite}, 90*24*time.Hour, f.now)
	if err != nil {
		t.Fatal(err)
	}
	userExportToken, err := f.store.IssueMCPToken(ctx, "user-1", "mcp-export", []string{mcpaccess.ScopeProfilesExport}, 90*24*time.Hour, f.now)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := f.store.IssueMCPToken(ctx, "admin-1", "mcp-admin", []string{mcpaccess.ScopeRequestsDecide}, 90*24*time.Hour, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.CreatePending(ctx, accounts.Account{ActorID: "reg-1", Login: "newuser1", PasswordHash: "synthetic-password-hash-1", DisplayName: "New User One"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CreatePending(ctx, accounts.Account{ActorID: "reg-2", Login: "newuser2", PasswordHash: "synthetic-password-hash-2", DisplayName: "New User Two"}); err != nil {
		t.Fatal(err)
	}
	rootPub := f.root.Public().(ed25519.PublicKey)
	verifier, err := trust.New("lab", rootPub, registry, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	service, err := commands.New("node-a", f.storage, verifier)
	if err != nil {
		t.Fatal(err)
	}
	f.auth.Submitter = service
	fx := &mcpConfirmationFixture{
		t: t, f: f, adminStore: adminStore,
		userToken: userToken, userExportToken: userExportToken, adminToken: adminToken,
		artifacts:  mcpaccess.NewExportArtifactStore(mcpaccess.ExportArtifactTTL, mcpaccess.ExportArtifactMaxEntries),
		exportGate: &fakeMCPExportGate{},
		allowFresh: true, allowOperator: true,
	}
	fx.backend = &mcptransport.NodeBackend{
		Store: f.storage, Admin: adminStore, Auth: f.auth, Registry: reg, Freshness: fresh,
		NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now },
	}
	if err := httpapi.RegisterOperatorMCPConfirmationsWithOptions(f.mux, f.auth, func(context.Context) error {
		if !fx.allowFresh {
			return trust.ErrStale
		}
		return nil
	}, func(*http.Request) bool { return fx.allowOperator }, httpapi.OperatorMCPOptions{
		ExportGate: fx.exportGate, Artifacts: fx.artifacts,
	}); err != nil {
		t.Fatal(err)
	}
	return fx
}

func (fx *mcpConfirmationFixture) userPrincipal() mcptransport.Principal {
	return mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: fx.userToken.Record.ID, Scopes: []string{mcpaccess.ScopeProfilesWrite}, TelegramBound: true}
}

func (fx *mcpConfirmationFixture) exportPrincipal() mcptransport.Principal {
	return mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: fx.userExportToken.Record.ID, Scopes: []string{mcpaccess.ScopeProfilesExport}, TelegramBound: true}
}

func (fx *mcpConfirmationFixture) adminPrincipal() mcptransport.Principal {
	return mcptransport.Principal{ActorID: "admin-1", Role: "admin", TokenID: fx.adminToken.Record.ID, Scopes: []string{mcpaccess.ScopeRequestsDecide}, TelegramBound: true}
}

func (fx *mcpConfirmationFixture) prepareCreate(op, name, profileID string) mcptransport.PendingActionView {
	fx.t.Helper()
	view, err := fx.backend.PrepareCreateProfile(context.Background(), fx.userPrincipal(), mcptransport.PrepareCreateProfileInput{
		OperationID: op, Name: name, Protocol: "awg", Route: "Direct", ProfileID: profileID,
	})
	if err != nil {
		fx.t.Fatalf("prepare create: %v", err)
	}
	return view
}

func (fx *mcpConfirmationFixture) prepareRequest(tool, requestID, reason, op string) mcptransport.PendingActionView {
	fx.t.Helper()
	var (
		view mcptransport.PendingActionView
		err  error
	)
	if tool == "prepare_reject_request" {
		view, err = fx.backend.PrepareRejectRequest(context.Background(), fx.adminPrincipal(), requestID, reason, op)
	} else {
		view, err = fx.backend.PrepareApproveRequest(context.Background(), fx.adminPrincipal(), requestID, op)
	}
	if err != nil {
		fx.t.Fatalf("prepare request: %v", err)
	}
	return view
}

func (fx *mcpConfirmationFixture) do(method, path, body string, withContentType bool) *httptest.ResponseRecorder {
	fx.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if withContentType {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	fx.f.mux.ServeHTTP(w, req)
	return w
}

func (fx *mcpConfirmationFixture) decide(id, decision string, telegramID int64) *httptest.ResponseRecorder {
	fx.t.Helper()
	raw, _ := json.Marshal(map[string]any{"decision": decision, "telegram_user_id": telegramID})
	return fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/"+id+"/decision", string(raw), true)
}

func decodeConfirmBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body: %v (%s)", err, w.Body.String())
	}
	return out
}

func errorCodeOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	body := decodeConfirmBody(t, w)
	errObj, _ := body["error"].(map[string]any)
	code, _ := errObj["code"].(string)
	return code
}

func (fx *mcpConfirmationFixture) pendingAction(id string) accounts.MCPPendingAction {
	fx.t.Helper()
	action, err := fx.f.store.GetMCPPendingAction(context.Background(), id)
	if err != nil {
		fx.t.Fatalf("get pending %s: %v", id, err)
	}
	return action
}

func (fx *mcpConfirmationFixture) authAuditText() string {
	fx.t.Helper()
	events, err := fx.f.store.Audit(context.Background(), 0, 100)
	if err != nil {
		fx.t.Fatal(err)
	}
	var out strings.Builder
	for _, ev := range events {
		out.WriteString(ev.ActorID + "|" + ev.Action + "|" + ev.Outcome + "|" + ev.Detail + "\n")
	}
	return out.String()
}

func TestOperatorMCPConfirmationsPendingListNotifyAndOperatorAuth(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	view := fx.prepareCreate("op-op-list", "Laptop", "p-op-list")

	fx.allowOperator = false
	if w := fx.do(http.MethodGet, "/admin/v1/mcp/confirmations/pending", "", false); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("operator gate list: %d %s", w.Code, w.Body.String())
	}
	fx.allowOperator = true
	w := fx.do(http.MethodGet, "/admin/v1/mcp/confirmations/pending", "", false)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pending list: %d %s", w.Code, w.Body.String())
	}
	var list struct {
		Confirmations []map[string]any `json:"confirmations"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Confirmations) != 1 {
		t.Fatalf("confirmations: %+v", list.Confirmations)
	}
	item := list.Confirmations[0]
	if item["id"] != view.ActionID || item["telegram_user_id"] != float64(42) || item["tool"] != "prepare_create_profile" ||
		item["summary"] == "" || item["expires_at"] == "" || item["created_at"] == "" {
		t.Fatalf("confirmation projection: %+v", item)
	}
	for _, forbidden := range []string{"token", fx.userToken.Token, fx.userToken.Record.ID, "p-op-list"} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Fatalf("pending list leaked %q: %s", forbidden, w.Body.String())
		}
	}

	// Notified endpoint requires operator mTLS and marks only pending actions.
	fx.allowOperator = false
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/"+view.ActionID+"/notified", "", false); w.Code != http.StatusForbidden {
		t.Fatalf("operator gate notified: %d", w.Code)
	}
	fx.allowOperator = true
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/"+view.ActionID+"/notified", "", false); w.Code != http.StatusNoContent || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("notified: %d %s", w.Code, w.Body.String())
	}
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/"+view.ActionID+"/notified", "", false); w.Code != http.StatusNoContent {
		t.Fatalf("repeat notified: %d %s", w.Code, w.Body.String())
	}
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/mcpact-missing/notified", "", false); w.Code != http.StatusNotFound || errorCodeOf(t, w) != "not_found" {
		t.Fatalf("missing notified: %d %s", w.Code, w.Body.String())
	}
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/bad%20id/notified", "", false); w.Code != http.StatusBadRequest || errorCodeOf(t, w) != "invalid_request" {
		t.Fatalf("invalid notified id: %d %s", w.Code, w.Body.String())
	}
	w = fx.do(http.MethodGet, "/admin/v1/mcp/confirmations/pending", "", false)
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Confirmations) != 0 {
		t.Fatalf("list after notified: %s %v", w.Body.String(), err)
	}
	// Decision body/validation and operator gate.
	if w := fx.do(http.MethodPost, "/admin/v1/mcp/confirmations/"+view.ActionID+"/decision", `{}`, true); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid decision: %d %s", w.Code, w.Body.String())
	}
	if w := fx.decide(view.ActionID, "maybe", 42); w.Code != http.StatusBadRequest || errorCodeOf(t, w) != "invalid_request" {
		t.Fatalf("invalid decision value: %d %s", w.Code, w.Body.String())
	}
	if w := fx.decide(view.ActionID, "approve", 0); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid telegram id: %d %s", w.Code, w.Body.String())
	}
	fx.allowOperator = false
	if w := fx.decide(view.ActionID, "approve", 42); w.Code != http.StatusForbidden {
		t.Fatalf("operator gate decision: %d %s", w.Code, w.Body.String())
	}
	fx.allowOperator = true
	if w := fx.decide("mcpact-missing", "approve", 42); w.Code != http.StatusNotFound || errorCodeOf(t, w) != "not_found" {
		t.Fatalf("missing decision: %d %s", w.Code, w.Body.String())
	}
}

func TestOperatorMCPConfirmationProfileExecuteWrongTelegramReplayRevokeExpiryLimit(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	ctx := context.Background()
	view := fx.prepareCreate("op-op-create", "Laptop", "p-op-create")

	// Wrong Telegram binding is rejected without changing pending or domain state.
	if w := fx.decide(view.ActionID, "approve", 999); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("wrong telegram: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(view.ActionID); got.Status != accounts.MCPPendingStatusPending {
		t.Fatalf("wrong telegram mutated pending: %+v", got)
	}
	if _, err := fx.f.storage.Get(ctx, "op-op-create"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("wrong telegram created operation: %v", err)
	}

	// Correct bound Telegram user approves; execution reuses the session pipeline.
	w := fx.decide(view.ActionID, "approve", 42)
	if w.Code != http.StatusOK {
		t.Fatalf("approve create: %d %s", w.Code, w.Body.String())
	}
	body := decodeConfirmBody(t, w)
	if body["status"] != "accepted" || body["operation_id"] != "op-op-create" {
		t.Fatalf("approve response: %+v", body)
	}
	result, _ := body["result"].(map[string]any)
	if result["status"] != "AcceptedLocally" || result["profile_id"] != "p-op-create" {
		t.Fatalf("approve result: %+v", result)
	}
	op, err := fx.f.storage.Get(ctx, "op-op-create")
	if err != nil || op.Status != storage.AcceptedLocally {
		t.Fatalf("stored operation: %+v %v", op, err)
	}
	if op.Command.UserID != "user-1" || op.Command.OwnerID != "node-a" || op.Command.ProfileID != "p-op-create" ||
		op.Command.Name != "Laptop" || op.Command.Protocol != "awg" || op.Command.Route != "Direct" || op.Command.Kind != "create" {
		t.Fatalf("operation command: %+v", op.Command)
	}
	// Same decision replay is idempotent and does not submit a second operation.
	w2 := fx.decide(view.ActionID, "approve", 42)
	if w2.Code != http.StatusOK || w2.Body.String() != w.Body.String() {
		t.Fatalf("replay: %d %s vs %s", w2.Code, w2.Body.String(), w.Body.String())
	}
	events, err := fx.f.storage.Audit(ctx, "op-op-create", 0, 10)
	if err != nil || len(events) != 1 || events[0].Outcome != string(storage.AcceptedLocally) {
		t.Fatalf("operation admission audit: %+v %v", events, err)
	}
	// Opposite decision conflicts; terminal result cannot be flipped.
	if w := fx.decide(view.ActionID, "reject", 42); w.Code != http.StatusConflict || errorCodeOf(t, w) != "conflict" {
		t.Fatalf("opposite terminal: %d %s", w.Code, w.Body.String())
	}
	if w := fx.decide(view.ActionID, "approve", 999); w.Code != http.StatusForbidden {
		t.Fatalf("foreign terminal replay: %d %s", w.Code, w.Body.String())
	}

	// Revoked token between prepare and confirmation fails closed and marks failed.
	revokeView := fx.prepareCreate("op-op-revoke", "Revoked", "p-op-revoke")
	if err := fx.f.store.RevokeMCPToken(ctx, "user-1", fx.userToken.Record.ID, fx.f.now); err != nil {
		t.Fatal(err)
	}
	if w := fx.decide(revokeView.ActionID, "approve", 42); w.Code != http.StatusForbidden {
		t.Fatalf("revoked token confirm: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(revokeView.ActionID); got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "forbidden") {
		t.Fatalf("revoked pending status: %+v", got)
	}
	if _, err := fx.f.storage.Get(ctx, "op-op-revoke"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("revoked token created operation: %v", err)
	}

	// Expired pending action is rejected with 410 and no state change.
	// Issue a fresh token for the expiry test because the previous one is revoked.
	newUserToken, err := fx.f.store.IssueMCPToken(ctx, "user-1", "mcp-user-2", []string{mcpaccess.ScopeProfilesWrite}, 90*24*time.Hour, fx.f.now)
	if err != nil {
		t.Fatal(err)
	}
	fx.userToken = newUserToken
	expireView := fx.prepareCreate("op-op-expire", "Expiring", "p-op-expire")
	fx.f.now = fx.f.now.Add(accounts.MCPPendingActionTTL + time.Second)
	if w := fx.decide(expireView.ActionID, "approve", 42); w.Code != http.StatusGone || errorCodeOf(t, w) != "expired" {
		t.Fatalf("expired confirm: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(expireView.ActionID); got.Status != accounts.MCPPendingStatusExpired {
		t.Fatalf("expired pending status: %+v", got)
	}
	if _, err := fx.f.storage.Get(ctx, "op-op-expire"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expired confirm created operation: %v", err)
	}

	// Profile limit is enforced at confirmation time, after prepare succeeded.
	limitOK := fx.prepareCreate("op-op-limit-ok", "Before Limit", "p-op-limit-ok")
	_ = limitOK
	limitPayload := []byte(`{"user_id":"user-1","limit_key":"profiles","value":0}`)
	limitIn, err := admin.DecodeLimitPayload(limitPayload)
	if err != nil {
		t.Fatal(err)
	}
	limitTarget, err := fx.adminStore.LimitTarget(limitIn)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(limitPayload)
	limitOp, _, err := fx.adminStore.CreateOperation(ctx, admin.OperationInput{
		OperationID: "admin-limit-zero", Action: "limit:write", ActorID: "admin-1", OwnerID: "node-a",
		TargetID: limitTarget, ExpectedVersion: 0, PayloadDigest: hex.EncodeToString(sum[:]), Payload: limitPayload,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.adminStore.HandleLimitWrite(ctx, limitOp, limitIn); err != nil {
		t.Fatal(err)
	}
	// New token, still valid, after time advance.
	limitToken, err := fx.f.store.IssueMCPToken(ctx, "user-1", "mcp-user-limit", []string{mcpaccess.ScopeProfilesWrite}, 90*24*time.Hour, fx.f.now)
	if err != nil {
		t.Fatal(err)
	}
	fx.userToken = limitToken
	overView := fx.prepareCreate("op-op-over-limit", "Over Limit", "p-op-over-limit")
	if w := fx.decide(overView.ActionID, "approve", 42); w.Code != http.StatusConflict || errorCodeOf(t, w) != "limit_exceeded" {
		t.Fatalf("limit exceeded confirm: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(overView.ActionID); got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "limit_exceeded") {
		t.Fatalf("limit pending status: %+v", got)
	}
	if _, err := fx.f.storage.Get(ctx, "op-op-over-limit"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("limit exceeded created operation: %v", err)
	}

	// Audit chain records prepare/confirm/result/admission without raw tokens.
	authAudit := fx.authAuditText()
	for _, want := range []string{
		"mcp_action_prepare|Allowed|",
		"mcp_action_confirm|Allowed|",
		"mcp_action_confirm|Denied|",
		"mcp_action_result|Allowed|",
		"mcp_action_result|Denied|",
	} {
		if !strings.Contains(authAudit, want) {
			t.Fatalf("auth audit missing %q:\n%s", want, authAudit)
		}
	}
	for _, secret := range []string{fx.userToken.Token, fx.adminToken.Token, "synthetic-password-hash"} {
		if strings.Contains(authAudit, secret) {
			t.Fatalf("auth audit leaked %q:\n%s", secret, authAudit)
		}
	}
}

func TestOperatorMCPCreateConfirmRejectsUnknownServerSelection(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	ctx := context.Background()
	params := []byte(`{"operation_id":"op-op-bad-server","tool":"prepare_create_profile","profile_id":"p-op-bad-server","name":"Bad server","protocol":"awg","route":"Direct","server_id":"node-missing"}`)
	sum := sha256.Sum256(params)
	action, err := fx.f.store.CreateMCPPendingAction(ctx, accounts.CreateMCPPendingActionInput{
		ActorID: "user-1", TokenID: fx.userToken.Record.ID, OperationID: "op-op-bad-server",
		Tool: "prepare_create_profile", TargetID: "p-op-bad-server",
		Params: params, ParamsDigest: hex.EncodeToString(sum[:]), Summary: "Create profile on unknown server",
		TTL: accounts.MCPPendingActionTTL, Now: fx.f.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	w := fx.decide(action.ID, "approve", 42)
	if w.Code != http.StatusBadRequest || errorCodeOf(t, w) != "invalid_request" || !strings.Contains(w.Body.String(), "unknown server_id") {
		t.Fatalf("unknown server confirm: %d %s", w.Code, w.Body.String())
	}
	got := fx.pendingAction(action.ID)
	if got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "invalid_request") {
		t.Fatalf("unknown server pending status: %+v", got)
	}
	if _, err := fx.f.storage.Get(ctx, "op-op-bad-server"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown server pending created operation: %v", err)
	}
}

func TestOperatorMCPConfirmationAdminRequestStaleTrustApproveRejectConflict(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	ctx := context.Background()

	// Stale trust blocks request approval without deciding the request.
	approve1 := fx.prepareRequest("prepare_approve_request", "reg-1", "", "op-admin-stale")
	fx.allowFresh = false
	if w := fx.decide(approve1.ActionID, "approve", 77); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "stale_trust" {
		t.Fatalf("stale trust confirm: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(approve1.ActionID); got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "stale_trust") {
		t.Fatalf("stale pending: %+v", got)
	}
	acc, err := fx.f.store.FindByActor(ctx, "reg-1")
	if err != nil || acc.Status != accounts.StatusPending {
		t.Fatalf("stale trust changed request: %+v %v", acc, err)
	}

	// Wrong Telegram user cannot approve even with fresh trust.
	fx.allowFresh = true
	approve2 := fx.prepareRequest("prepare_approve_request", "reg-1", "", "op-admin-2")
	if w := fx.decide(approve2.ActionID, "approve", 999); w.Code != http.StatusForbidden {
		t.Fatalf("wrong telegram admin: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(approve2.ActionID); got.Status != accounts.MCPPendingStatusPending {
		t.Fatalf("wrong telegram mutated admin pending: %+v", got)
	}
	// Approve executes decideAnyRequest with admin actor.
	w := fx.decide(approve2.ActionID, "approve", 77)
	if w.Code != http.StatusOK {
		t.Fatalf("admin approve: %d %s", w.Code, w.Body.String())
	}
	body := decodeConfirmBody(t, w)
	if body["status"] != "applied" {
		t.Fatalf("admin approve status: %+v", body)
	}
	result, _ := body["result"].(map[string]any)
	if result["status"] != "Applied" || result["request_status"] != "Approved" || result["decision"] != "approve" || result["request_id"] != "reg-1" {
		t.Fatalf("admin approve result: %+v", result)
	}
	acc, err = fx.f.store.FindByActor(ctx, "reg-1")
	if err != nil || acc.Status != accounts.StatusActive || acc.DecidedBy != "admin-1" {
		t.Fatalf("registration after approve: %+v %v", acc, err)
	}
	// Idempotent replay does not execute twice.
	w2 := fx.decide(approve2.ActionID, "approve", 77)
	if w2.Code != http.StatusOK || w2.Body.String() != w.Body.String() {
		t.Fatalf("admin replay: %d %s vs %s", w2.Code, w2.Body.String(), w.Body.String())
	}
	audit := fx.authAuditText()
	if count := strings.Count(audit, "registration_decided|Approved"); count != 1 {
		t.Fatalf("replayed approval executed %d times:\n%s", count, audit)
	}
	if w := fx.decide(approve2.ActionID, "reject", 77); w.Code != http.StatusConflict {
		t.Fatalf("opposite admin decision: %d %s", w.Code, w.Body.String())
	}

	// Prepare reject with mandatory reason, decline pending action first, then
	// execute on a fresh prepared action.
	rejectDeclined := fx.prepareRequest("prepare_reject_request", "reg-2", "duplicate account", "op-admin-decline")
	if w := fx.decide(rejectDeclined.ActionID, "reject", 77); w.Code != http.StatusOK || decodeConfirmBody(t, w)["status"] != "rejected" {
		t.Fatalf("declined pending action: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(rejectDeclined.ActionID); got.Status != accounts.MCPPendingStatusRejected || got.DecidedBy != "telegram:77" {
		t.Fatalf("declined pending: %+v", got)
	}
	if w := fx.decide(rejectDeclined.ActionID, "approve", 77); w.Code != http.StatusConflict {
		t.Fatalf("approve declined action: %d %s", w.Code, w.Body.String())
	}
	acc, err = fx.f.store.FindByActor(ctx, "reg-2")
	if err != nil || acc.Status != accounts.StatusPending {
		t.Fatalf("declined action changed request: %+v %v", acc, err)
	}

	rejectAction := fx.prepareRequest("prepare_reject_request", "reg-2", "synthetic reject reason", "op-admin-reject")
	if w := fx.decide(rejectAction.ActionID, "approve", 77); w.Code != http.StatusOK {
		t.Fatalf("execute reject: %d %s", w.Code, w.Body.String())
	} else {
		body = decodeConfirmBody(t, w)
		result, _ = body["result"].(map[string]any)
		if body["status"] != "applied" || result["decision"] != "reject" || result["request_status"] != "Rejected" {
			t.Fatalf("reject result: %+v", body)
		}
	}
	acc, err = fx.f.store.FindByActor(ctx, "reg-2")
	if err != nil || acc.Status != accounts.StatusRejected || acc.DecisionReason != "synthetic reject reason" || acc.DecidedBy != "admin-1" {
		t.Fatalf("registration after reject: %+v %v", acc, err)
	}
	// Already decided request cannot be prepared again.
	if _, err := fx.backend.PrepareApproveRequest(ctx, fx.adminPrincipal(), "reg-2", "op-admin-after"); !errors.Is(err, mcptransport.ErrConflict) {
		t.Fatalf("prepare decided request: %v", err)
	}
	// Audit has safe chain and no password hashes or raw tokens.
	audit = fx.authAuditText()
	for _, secret := range []string{fx.adminToken.Token, fx.userToken.Token, "synthetic-password-hash"} {
		if strings.Contains(audit, secret) {
			t.Fatalf("admin confirm audit leaked %q:\n%s", secret, audit)
		}
	}
	for _, want := range []string{"mcp_action_confirm|Allowed|", "mcp_action_result|Allowed|", "registration_decided|Rejected"} {
		if !strings.Contains(audit, want) {
			t.Fatalf("admin confirm audit missing %q:\n%s", want, audit)
		}
	}
}
