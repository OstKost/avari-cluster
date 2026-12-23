package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

type rpcResponseBody struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (fx *mcpConfirmationFixture) createExportProfile(profileID, actorID, name string) profiles.Profile {
	fx.t.Helper()
	ctx := context.Background()
	opID := "op-state-" + profileID
	cmd := profiles.Command{
		OperationID: opID, ProfileID: profileID, OwnerID: "node-a", Protocol: "awg",
		Kind: profiles.Create, Name: name, Route: "Direct", UserID: actorID,
	}
	if _, err := fx.f.storage.Accept(ctx, cmd); err != nil {
		fx.t.Fatal(err)
	}
	decision, err := fx.f.storage.Decide(ctx, "node-a", opID)
	if err != nil || decision.Profile == nil {
		fx.t.Fatalf("decide %s: %+v %v", profileID, decision, err)
	}
	if err := fx.f.storage.ConfirmRuntime(ctx, opID, *decision.Profile); err != nil {
		fx.t.Fatal(err)
	}
	return *decision.Profile
}

func (fx *mcpConfirmationFixture) mutateExportProfile(profileID string, kind profiles.Kind, opID string) profiles.Profile {
	fx.t.Helper()
	ctx := context.Background()
	current, err := fx.f.storage.Profile(ctx, profileID)
	if err != nil {
		fx.t.Fatal(err)
	}
	cmd := profiles.Command{
		OperationID: opID, ProfileID: profileID, OwnerID: "node-a",
		Kind: kind, ExpectedVersion: current.Version,
	}
	if _, err := fx.f.storage.Accept(ctx, cmd); err != nil {
		fx.t.Fatal(err)
	}
	decision, err := fx.f.storage.Decide(ctx, "node-a", opID)
	if err != nil || decision.Profile == nil {
		fx.t.Fatalf("decide %s: %+v %v", opID, decision, err)
	}
	if err := fx.f.storage.ConfirmRuntime(ctx, opID, *decision.Profile); err != nil {
		fx.t.Fatal(err)
	}
	return *decision.Profile
}

func (fx *mcpConfirmationFixture) prepareExport(op, profileID string) mcptransport.PendingActionView {
	fx.t.Helper()
	view, err := fx.backend.PrepareExportProfile(context.Background(), fx.exportPrincipal(), profileID, op)
	if err != nil {
		fx.t.Fatalf("prepare export %s: %v", profileID, err)
	}
	return view
}

func TestOperatorMCPExportApproveArtifactAndReplay(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	ctx := context.Background()
	profile := fx.createExportProfile("p-exp-1", "user-1", "Work Laptop")
	if profile.Version != 1 {
		t.Fatalf("profile: %+v", profile)
	}
	config := []byte("synthetic-config-secret\n" + "vless" + "://synthetic@127.0.0.1:443\n")
	fx.exportGate.set(config, nil)
	view := fx.prepareExport("op-export-1", "p-exp-1")
	if view.Status != "pending" || view.Tool != "prepare_export_profile" || view.OperationID != "op-export-1" ||
		!strings.Contains(view.Summary, "Work Laptop") || !strings.HasPrefix(view.ActionID, "mcpact-") {
		t.Fatalf("prepare export view: %+v", view)
	}
	if pending, err := fx.f.store.GetMCPPendingAction(ctx, view.ActionID); err != nil ||
		pending.Status != accounts.MCPPendingStatusPending || pending.TargetID != "p-exp-1" ||
		!strings.Contains(pending.ParamsJSON, `"profile_id":"p-exp-1"`) || pending.ResultJSON != "" {
		t.Fatalf("pending export action: %+v %v", pending, err)
	}

	// Wrong Telegram binding cannot approve and does not export.
	if w := fx.decide(view.ActionID, "approve", 999); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("wrong telegram: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(view.ActionID); got.Status != accounts.MCPPendingStatusPending {
		t.Fatalf("wrong telegram mutated pending: %+v", got)
	}
	if fx.exportGate.callCount() != 0 || len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatalf("wrong telegram exported: calls=%d", fx.exportGate.callCount())
	}

	w := fx.decide(view.ActionID, "approve", 42)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("approve export: %d %s", w.Code, w.Body.String())
	}
	body := decodeConfirmBody(t, w)
	if body["status"] != "applied" || body["operation_id"] != "op-export-1" {
		t.Fatalf("approve response: %+v", body)
	}
	result, _ := body["result"].(map[string]any)
	if result["status"] != "Applied" || result["profile_id"] != "p-exp-1" || result["filename"] != "avari-p-exp-1.conf" ||
		result["size"] != float64(len(config)) || result["qr_available"] != true || result["artifact_id"] == "" || result["sha256"] == "" {
		t.Fatalf("approve result: %+v", result)
	}
	sum := sha256.Sum256(config)
	wantSHA := hex.EncodeToString(sum[:])
	if result["sha256"] != wantSHA || result["expires_at"] != fx.f.now.Add(mcpaccess.ExportArtifactTTL).UTC().Format(time.RFC3339) {
		t.Fatalf("result metadata: %+v", result)
	}
	artifact, _ := body["artifact"].(map[string]any)
	if artifact == nil {
		t.Fatalf("missing delivery artifact: %+v", body)
	}
	if artifact["filename"] != "avari-p-exp-1.conf" || artifact["qr_available"] != true ||
		artifact["size"] != float64(len(config)) || artifact["sha256"] != wantSHA ||
		artifact["expires_at"] != result["expires_at"] {
		t.Fatalf("artifact metadata: %+v", artifact)
	}
	configB64, _ := artifact["config_base64"].(string)
	decodedConfig, err := base64.StdEncoding.DecodeString(configB64)
	if err != nil || !bytes.Equal(decodedConfig, config) {
		t.Fatalf("config_base64 decode: %v", err)
	}
	qrB64, _ := artifact["qr_png_base64"].(string)
	decodedQR, err := base64.StdEncoding.DecodeString(qrB64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(decodedQR))
	if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
		t.Fatalf("QR PNG decode: %v bounds=%v", err, img)
	}
	rawBody := w.Body.String()
	for _, forbidden := range []string{"synthetic-config-secret", "vless://", fx.userExportToken.Token} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("decision response leaked plaintext %q", forbidden)
		}
	}

	// Pending result stores only safe metadata; artifact is not persisted.
	stored := fx.pendingAction(view.ActionID)
	if stored.Status != accounts.MCPPendingStatusApplied || stored.ResultJSON == "" ||
		strings.Contains(stored.ResultJSON, "synthetic-config-secret") || strings.Contains(stored.ResultJSON, "vless://") ||
		strings.Contains(stored.ResultJSON, configB64) || strings.Contains(stored.ResultJSON, qrB64) ||
		strings.Contains(stored.ParamsJSON, "synthetic-config-secret") {
		t.Fatalf("stored pending leaked artifact: %+v", stored)
	}
	// Exactly one actor-bound artifact exists for MCP resources.
	list := fx.artifacts.List("user-1", fx.f.now)
	if len(list) != 1 || list[0].ID != result["artifact_id"] || list[0].ProfileID != "p-exp-1" ||
		list[0].Filename != "avari-p-exp-1.conf" || list[0].Size != len(config) ||
		list[0].SHA256 != wantSHA || !list[0].QRAvailable {
		t.Fatalf("artifact list: %+v", list)
	}
	if foreign := fx.artifacts.List("user-2", fx.f.now); len(foreign) != 0 {
		t.Fatalf("foreign artifact list: %+v", foreign)
	}

	// Replaying approve is idempotent, does not re-export and does not
	// re-deliver the one-time artifact bytes.
	w2 := fx.decide(view.ActionID, "approve", 42)
	if w2.Code != http.StatusOK {
		t.Fatalf("replay approve: %d %s", w2.Code, w2.Body.String())
	}
	replayBody := decodeConfirmBody(t, w2)
	if replayBody["status"] != "applied" {
		t.Fatalf("replay status: %+v", replayBody)
	}
	if _, ok := replayBody["artifact"]; ok {
		t.Fatalf("replay re-delivered artifact: %+v", replayBody)
	}
	if fx.exportGate.callCount() != 1 {
		t.Fatalf("replay executed export %d times", fx.exportGate.callCount())
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 1 {
		t.Fatal("replay created another artifact")
	}
	if w := fx.decide(view.ActionID, "reject", 42); w.Code != http.StatusConflict || errorCodeOf(t, w) != "conflict" {
		t.Fatalf("reject after applied: %d %s", w.Code, w.Body.String())
	}

	// Audit records safe artifact metadata/hash only.
	audit := fx.authAuditText()
	for _, want := range []string{
		"mcp_action_prepare|Allowed|",
		"mcp_action_confirm|Allowed|",
		"mcp_action_result|Allowed|",
		"mcp_export_artifact|Allowed|action_id=" + view.ActionID + " profile_id=p-exp-1 artifact_id=" + result["artifact_id"].(string),
		"size=" + strings.TrimSpace(jsonNumber(len(config))),
		"qr_available=true",
		"sha256=" + wantSHA,
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{
		"mcp-export", fx.userExportToken.Token, "synthetic-config-secret", "vless://",
		configB64, qrB64, "synthetic-password-hash",
	} {
		if strings.Contains(audit, secret) {
			t.Fatalf("audit leaked %q:\n%s", secret, audit)
		}
	}

	// The shared artifact store is readable once through the MCP resources
	// endpoint with the same bearer token; the second read is rejected.
	handler, err := mcptransport.NewHandler(mcptransport.Options{
		Authenticate: mcptransport.TokenAuthenticator{Store: fx.f.store, Now: func() time.Time { return fx.f.now }}.Authenticate,
		Backend:      fx.backend,
		Resources:    fx.artifacts,
		Now:          func() time.Time { return fx.f.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	rpc := func(method string, params any) rpcResponseBody {
		raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 5, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp/v1", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+fx.userExportToken.Token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("resource rpc %s: %d %s", method, w.Code, w.Body.String())
		}
		var env rpcResponseBody
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env
	}
	listEnv := rpc("resources/list", map[string]any{})
	if listEnv.Error != nil || !strings.Contains(string(listEnv.Result), "avari://exports/"+result["artifact_id"].(string)) {
		t.Fatalf("resources/list after approve: %+v %s", listEnv.Error, listEnv.Result)
	}
	readEnv := rpc("resources/read", map[string]any{"uri": "avari://exports/" + result["artifact_id"].(string)})
	if readEnv.Error != nil || !strings.Contains(string(readEnv.Result), configB64) || !strings.Contains(string(readEnv.Result), qrB64) {
		t.Fatalf("resources/read after approve: %+v %s", readEnv.Error, readEnv.Result)
	}
	second := rpc("resources/read", map[string]any{"uri": "avari://exports/" + result["artifact_id"].(string)})
	if second.Error == nil || second.Error.Code != -32002 {
		t.Fatalf("second resources/read: %+v", second.Error)
	}
}

func jsonNumber(n int) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

func TestOperatorMCPExportRejectAndMissingGate(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	fx.createExportProfile("p-exp-reject", "user-1", "Rejected Export")
	fx.exportGate.set([]byte("must-not-be-exported"), nil)
	view := fx.prepareExport("op-export-reject", "p-exp-reject")
	w := fx.decide(view.ActionID, "reject", 42)
	if w.Code != http.StatusOK {
		t.Fatalf("reject export: %d %s", w.Code, w.Body.String())
	}
	body := decodeConfirmBody(t, w)
	if body["status"] != "rejected" {
		t.Fatalf("reject response: %+v", body)
	}
	if _, ok := body["artifact"]; ok {
		t.Fatalf("reject response included artifact: %+v", body)
	}
	if fx.exportGate.callCount() != 0 || len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatalf("reject exported: calls=%d", fx.exportGate.callCount())
	}
	if got := fx.pendingAction(view.ActionID); got.Status != accounts.MCPPendingStatusRejected || strings.Contains(got.ResultJSON, "must-not-be-exported") {
		t.Fatalf("rejected pending: %+v", got)
	}
	if w := fx.decide(view.ActionID, "approve", 42); w.Code != http.StatusConflict {
		t.Fatalf("approve rejected: %d %s", w.Code, w.Body.String())
	}
	if fx.exportGate.callCount() != 0 {
		t.Fatal("approve after reject exported")
	}
}

func TestOperatorMCPExportEligibilityAndExportFailures(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	ctx := context.Background()

	// Foreign, missing and inactive profiles fail safe at prepare.
	fx.createExportProfile("p-exp-foreign", "user-2", "Foreign Export")
	for _, id := range []string{"p-exp-foreign", "missing"} {
		if _, err := fx.backend.PrepareExportProfile(ctx, fx.exportPrincipal(), id, "op-prepare-"+id); !errors.Is(err, mcptransport.ErrNotFound) {
			t.Fatalf("prepare %s: %v", id, err)
		}
	}
	fx.createExportProfile("p-exp-rev-prep", "user-1", "Revoked At Prepare")
	fx.mutateExportProfile("p-exp-rev-prep", profiles.Revoke, "op-revoke-prep")
	if _, err := fx.backend.PrepareExportProfile(ctx, fx.exportPrincipal(), "p-exp-rev-prep", "op-prepare-rev"); !errors.Is(err, mcptransport.ErrConflict) {
		t.Fatalf("prepare revoked profile: %v", err)
	}
	// No export token scope / wrong backend.
	if _, err := fx.backend.PrepareExportProfile(ctx, mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: fx.userToken.Record.ID, Scopes: []string{mcpaccess.ScopeProfilesWrite}}, "p-exp-foreign", ""); !errors.Is(err, mcptransport.ErrForbidden) {
		t.Fatalf("prepare without export scope: %v", err)
	}

	// Revoked between prepare and approval.
	fx.createExportProfile("p-exp-revoke", "user-1", "Revoke Before Approve")
	fx.exportGate.set([]byte("revoked-config-secret"), nil)
	revokeView := fx.prepareExport("op-export-revoke", "p-exp-revoke")
	fx.mutateExportProfile("p-exp-revoke", profiles.Revoke, "op-revoke-after-prepare")
	if w := fx.decide(revokeView.ActionID, "approve", 42); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("approve revoked profile: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(revokeView.ActionID); got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "forbidden") {
		t.Fatalf("revoked pending: %+v", got)
	}
	if strings.Contains(wBody(fx, revokeView.ActionID), "revoked-config-secret") {
		t.Fatal("revoked response leaked config")
	}
	if fx.exportGate.callCount() != 0 || len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatalf("revoked export ran: calls=%d", fx.exportGate.callCount())
	}

	// Blocked between prepare and approval.
	fx.createExportProfile("p-exp-block", "user-1", "Block Before Approve")
	blockView := fx.prepareExport("op-export-block", "p-exp-block")
	fx.mutateExportProfile("p-exp-block", profiles.Block, "op-block-after-prepare")
	if w := fx.decide(blockView.ActionID, "approve", 42); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("approve blocked profile: %d %s", w.Code, w.Body.String())
	}
	if fx.exportGate.callCount() != 0 || len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatalf("blocked export ran: calls=%d", fx.exportGate.callCount())
	}

	// Runtime export failure fails safely without artifact.
	fx.createExportProfile("p-exp-fail", "user-1", "Export Failure")
	fx.exportGate.set(nil, errors.New("runtime-secret-error"))
	failView := fx.prepareExport("op-export-fail", "p-exp-fail")
	w := fx.decide(failView.ActionID, "approve", 42)
	if w.Code != http.StatusServiceUnavailable || errorCodeOf(t, w) != "unavailable" {
		t.Fatalf("export failure: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "runtime-secret-error") || strings.Contains(w.Body.String(), "runtime-secret") {
		t.Fatal("export failure leaked internal error")
	}
	if got := fx.pendingAction(failView.ActionID); got.Status != accounts.MCPPendingStatusFailed || !strings.Contains(got.ResultJSON, "unavailable") {
		t.Fatalf("failed pending: %+v", got)
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatal("export failure created artifact")
	}

	// Oversized config (>12000 bytes) fails safely.
	fx.createExportProfile("p-exp-huge", "user-1", "Too Large")
	fx.exportGate.set(bytes.Repeat([]byte("A"), mcpaccess.ExportArtifactMaxConfig+1), nil)
	bigView := fx.prepareExport("op-export-huge", "p-exp-huge")
	if w := fx.decide(bigView.ActionID, "approve", 42); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("oversized export: %d %s", w.Code, w.Body.String())
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatal("oversized export created artifact")
	}

	// Profile changed during the runtime export: post-check rejects artifact.
	fx.createExportProfile("p-exp-change", "user-1", "Changed During Export")
	fx.exportGate.set([]byte("changed-config-secret"), nil)
	fx.exportGate.setHook(func() {
		fx.mutateExportProfile("p-exp-change", profiles.Block, "op-block-during-export")
	})
	changeView := fx.prepareExport("op-export-change", "p-exp-change")
	w = fx.decide(changeView.ActionID, "approve", 42)
	if w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("profile changed during export: %d %s", w.Code, w.Body.String())
	}
	fx.exportGate.setHook(nil)
	if got := fx.pendingAction(changeView.ActionID); got.Status != accounts.MCPPendingStatusFailed {
		t.Fatalf("changed pending: %+v", got)
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatal("changed profile created artifact")
	}

	// Revoked token between prepare and approval fails closed.
	fx.createExportProfile("p-exp-token", "user-1", "Token Revoked")
	fx.exportGate.set([]byte("token-config-secret"), nil)
	tokenView := fx.prepareExport("op-export-token", "p-exp-token")
	if err := fx.f.store.RevokeMCPToken(ctx, "user-1", fx.userExportToken.Record.ID, fx.f.now); err != nil {
		t.Fatal(err)
	}
	if w := fx.decide(tokenView.ActionID, "approve", 42); w.Code != http.StatusForbidden || errorCodeOf(t, w) != "forbidden" {
		t.Fatalf("revoked token export: %d %s", w.Code, w.Body.String())
	}
	if got := fx.pendingAction(tokenView.ActionID); got.Status != accounts.MCPPendingStatusFailed {
		t.Fatalf("revoked token pending: %+v", got)
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 0 {
		t.Fatal("revoked token created artifact")
	}

	audit := fx.authAuditText()
	for _, want := range []string{
		"mcp_export_artifact|Denied|",
		"mcp_export_artifact|Error|",
		"reason=forbidden",
		"reason=unavailable",
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{
		fx.userExportToken.Token, "runtime-secret-error", "revoked-config-secret",
		"changed-config-secret", "token-config-secret", "synthetic-password-hash",
	} {
		if strings.Contains(audit, secret) {
			t.Fatalf("audit leaked %q:\n%s", secret, audit)
		}
	}
}

// wBody re-issues a decision to capture the safe error body for a failed
// export action without mutating terminal state (replay returns stored error).
func wBody(fx *mcpConfirmationFixture, actionID string) string {
	w := fx.decide(actionID, "approve", 42)
	return w.Body.String()
}

func TestOperatorMCPExportQRUnavailableAndLargeConfig(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	fx.createExportProfile("p-exp-large", "user-1", "Large Export")
	config := bytes.Repeat([]byte("A"), 4000)
	fx.exportGate.set(config, nil)
	view := fx.prepareExport("op-export-large", "p-exp-large")
	w := fx.decide(view.ActionID, "approve", 42)
	if w.Code != http.StatusOK {
		t.Fatalf("large export: %d %s", w.Code, w.Body.String())
	}
	body := decodeConfirmBody(t, w)
	artifact, _ := body["artifact"].(map[string]any)
	if artifact == nil || artifact["qr_available"] != false || artifact["size"] != float64(len(config)) {
		t.Fatalf("large export artifact: %+v", body)
	}
	if _, ok := artifact["qr_png_base64"]; ok {
		t.Fatalf("QR bytes present for oversized QR config: %+v", artifact)
	}
	decoded, err := base64.StdEncoding.DecodeString(artifact["config_base64"].(string))
	if err != nil || !bytes.Equal(decoded, config) {
		t.Fatalf("large export config mismatch: %v", err)
	}
	list := fx.artifacts.List("user-1", fx.f.now)
	if len(list) != 1 || list[0].QRAvailable || list[0].Size != len(config) {
		t.Fatalf("large artifact metadata: %+v", list)
	}
	// Artifact is still readable once via MCP resources and contains only the file.
	artifactID := list[0].ID
	got, ok := fx.artifacts.Consume("user-1", artifactID, fx.f.now)
	if !ok || !bytes.Equal(got.Config, config) || len(got.QRPNG) != 0 || got.QRAvailable {
		t.Fatalf("large artifact consume: ok=%v qr=%d", ok, len(got.QRPNG))
	}
	if _, ok := fx.artifacts.Consume("user-1", artifactID, fx.f.now); ok {
		t.Fatal("large artifact consumed twice")
	}
	audit := fx.authAuditText()
	if strings.Contains(audit, base64.StdEncoding.EncodeToString(config)) || strings.Contains(audit, string(config)) {
		t.Fatal("large config leaked into audit")
	}
	if !strings.Contains(audit, "qr_available=false") {
		t.Fatalf("audit missing qr_available=false:\n%s", audit)
	}
}

func TestOperatorMCPExportConcurrentApproveExecutesOnce(t *testing.T) {
	fx := newMCPConfirmationFixture(t)
	fx.createExportProfile("p-exp-concurrent", "user-1", "Concurrent Export")
	config := []byte("synthetic-concurrent-config")
	fx.exportGate.set(config, nil)
	view := fx.prepareExport("op-export-concurrent", "p-exp-concurrent")
	const workers = 8
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- fx.decide(view.ActionID, "approve", 42)
		}()
	}
	wg.Wait()
	close(results)
	applied := 0
	withArtifact := 0
	conflicts := 0
	for w := range results {
		switch w.Code {
		case http.StatusOK:
			body := decodeConfirmBody(t, w)
			if body["status"] == "applied" {
				applied++
			}
			if _, ok := body["artifact"]; ok {
				withArtifact++
			}
		case http.StatusConflict:
			conflicts++
		default:
			t.Fatalf("unexpected concurrent response: %d %s", w.Code, w.Body.String())
		}
	}
	if applied+conflicts != workers || applied < 1 {
		t.Fatalf("concurrent statuses: applied=%d conflicts=%d total=%d", applied, conflicts, workers)
	}
	if withArtifact != 1 || fx.exportGate.callCount() != 1 {
		t.Fatalf("concurrent approve executed=%d artifactsDelivered=%d conflicts=%d", fx.exportGate.callCount(), withArtifact, conflicts)
	}
	if len(fx.artifacts.List("user-1", fx.f.now)) != 1 {
		t.Fatal("concurrent approve created multiple artifacts")
	}
}
