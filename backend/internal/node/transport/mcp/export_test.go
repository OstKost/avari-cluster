package mcp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

func confirmedTestProfile(t *testing.T, store *storage.Store, owner, actorID, profileID, name string) profiles.Profile {
	t.Helper()
	ctx := context.Background()
	opID := "op-confirm-" + profileID
	cmd := profiles.Command{
		OperationID: opID, ProfileID: profileID, OwnerID: owner, Protocol: "awg",
		Kind: profiles.Create, Name: name, Route: "Direct", UserID: actorID,
	}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	decision, err := store.Decide(ctx, owner, opID)
	if err != nil || decision.Profile == nil {
		t.Fatalf("decide %s: %+v %v", profileID, decision, err)
	}
	if err := store.ConfirmRuntime(ctx, opID, *decision.Profile); err != nil {
		t.Fatal(err)
	}
	return *decision.Profile
}

func mutateTestProfile(t *testing.T, store *storage.Store, owner, profileID string, kind profiles.Kind, opID string) profiles.Profile {
	t.Helper()
	ctx := context.Background()
	current, err := store.Profile(ctx, profileID)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{
		OperationID: opID, ProfileID: profileID, OwnerID: owner,
		Kind: kind, ExpectedVersion: current.Version,
	}
	if _, err := store.Accept(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	decision, err := store.Decide(ctx, owner, opID)
	if err != nil || decision.Profile == nil {
		t.Fatalf("decide %s: %+v %v", opID, decision, err)
	}
	if err := store.ConfirmRuntime(ctx, opID, *decision.Profile); err != nil {
		t.Fatal(err)
	}
	return *decision.Profile
}

func TestMCPPrepareExportProfileValidationIdempotencyAndRedaction(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	confirmedTestProfile(t, f.storage, "node-a", "user-1", "p-exp-1", "Work Laptop")
	confirmedTestProfile(t, f.storage, "node-a", "user-1", "p-exp-2", "Second")
	confirmedTestProfile(t, f.storage, "node-a", "user-2", "p-exp-foreign", "Foreign")
	confirmedTestProfile(t, f.storage, "node-a", "user-1", "p-exp-blocked", "Blocked")
	mutateTestProfile(t, f.storage, "node-a", "p-exp-blocked", profiles.Block, "op-block-p-exp-blocked")
	confirmedTestProfile(t, f.storage, "node-a", "user-1", "p-exp-revoked", "Revoked")
	mutateTestProfile(t, f.storage, "node-a", "p-exp-revoked", profiles.Revoke, "op-revoke-p-exp-revoked")
	// Pending create exists in desired state but is not confirmed in runtime.
	pendingCmd := profiles.Command{OperationID: "op-exp-pending", ProfileID: "p-exp-pending", OwnerID: "node-a", Protocol: "awg", Kind: profiles.Create, Name: "Pending", Route: "Direct", UserID: "user-1"}
	if _, err := f.storage.Accept(ctx, pendingCmd); err != nil {
		t.Fatal(err)
	}
	if _, err := f.storage.Decide(ctx, "node-a", "op-exp-pending"); err != nil {
		t.Fatal(err)
	}

	exportToken := mustIssueToken(t, f.accounts, "user-1", "export-agent", []string{mcpaccess.ScopeProfilesExport}, 90*24*time.Hour, f.now)
	names := toolNames(f.listTools(t, exportToken))
	if len(names) != 2 || names[0] != "get_me" || names[1] != "prepare_export_profile" {
		t.Fatalf("export token tools=%v", names)
	}
	for _, token := range []string{f.userToken, f.userWriteToken} {
		for _, name := range toolNames(f.listTools(t, token)) {
			if name == "prepare_export_profile" {
				t.Fatalf("token without profiles:export listed prepare_export_profile")
			}
		}
	}

	args := map[string]any{"profile_id": "p-exp-1", "operation_id": "op-mcp-export-1"}
	_, _, tr, data := f.callTool(t, exportToken, "prepare_export_profile", args)
	if tr.IsError {
		t.Fatalf("prepare export: %+v %+v", tr, data)
	}
	actionID, _ := data["action_id"].(string)
	if !strings.HasPrefix(actionID, "mcpact-") || data["operation_id"] != "op-mcp-export-1" ||
		data["status"] != "pending" || data["tool"] != "prepare_export_profile" ||
		!strings.Contains(data["summary"].(string), "Work Laptop") || data["expires_at"] == "" {
		t.Fatalf("prepare export view: %+v", data)
	}
	for _, forbidden := range []string{"config", "vless://", "subscription", "qr", "base64", "private_key", exportToken} {
		if strings.Contains(strings.ToLower(string(tr.StructuredContent)), strings.ToLower(forbidden)) {
			t.Fatalf("prepare export result leaked %q: %s", forbidden, tr.StructuredContent)
		}
	}
	pending, err := f.accounts.GetMCPPendingAction(ctx, actionID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != accounts.MCPPendingStatusPending || pending.ActorID != "user-1" ||
		pending.Tool != "prepare_export_profile" || pending.TargetID != "p-exp-1" ||
		pending.TelegramUserID != 42 || pending.ResultJSON != "" {
		t.Fatalf("stored pending: %+v", pending)
	}
	if pending.ParamsJSON != `{"operation_id":"op-mcp-export-1","tool":"prepare_export_profile","profile_id":"p-exp-1"}` {
		t.Fatalf("stored params: %s", pending.ParamsJSON)
	}
	if len(pending.ParamsDigest) != 64 {
		t.Fatalf("digest=%q", pending.ParamsDigest)
	}
	// No runtime/domain state changed by prepare.
	if _, err := f.storage.Get(ctx, "op-mcp-export-1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("prepare created operation: %v", err)
	}
	profile, err := f.storage.Profile(ctx, "p-exp-1")
	if err != nil || profile.Version != 1 {
		t.Fatalf("prepare mutated profile: %+v %v", profile, err)
	}

	// Idempotent replay and conflict on changed canonical parameters.
	_, _, tr, replay := f.callTool(t, exportToken, "prepare_export_profile", args)
	if tr.IsError || replay["action_id"] != actionID || replay["operation_id"] != "op-mcp-export-1" {
		t.Fatalf("idempotent prepare: %+v %+v", tr, replay)
	}
	_, _, tr, data = f.callTool(t, exportToken, "prepare_export_profile", map[string]any{"profile_id": "p-exp-2", "operation_id": "op-mcp-export-1"})
	if !tr.IsError || toolErrorCode(t, data) != "conflict" {
		t.Fatalf("operation conflict: %+v %+v", tr, data)
	}

	// Eligibility/ownership mapping.
	for _, id := range []string{"p-exp-foreign", "missing"} {
		_, _, tr, data = f.callTool(t, exportToken, "prepare_export_profile", map[string]any{"profile_id": id})
		if !tr.IsError || toolErrorCode(t, data) != "not_found" {
			t.Fatalf("export %s: %+v %+v", id, tr, data)
		}
	}
	for _, id := range []string{"p-exp-blocked", "p-exp-revoked", "p-exp-pending"} {
		_, _, tr, data = f.callTool(t, exportToken, "prepare_export_profile", map[string]any{"profile_id": id})
		if !tr.IsError || toolErrorCode(t, data) != "conflict" {
			t.Fatalf("export %s: %+v %+v", id, tr, data)
		}
	}
	for _, bad := range []map[string]any{
		{},
		{"profile_id": "bad id!"},
		{"profile_id": "p-exp-1", "operation_id": "bad id!"},
		{"profile_id": "p-exp-1", "extra": true},
		{"profile_id": "p-exp-1", "operation_id": strings.Repeat("x", 129)},
	} {
		_, _, tr, data = f.callTool(t, exportToken, "prepare_export_profile", bad)
		if !tr.IsError || toolErrorCode(t, data) != "invalid_request" {
			t.Fatalf("invalid export args %+v: %+v %+v", bad, tr, data)
		}
	}
	// Role/scope enforcement.
	_, _, tr, data = f.callTool(t, f.userToken, "prepare_export_profile", map[string]any{"profile_id": "p-exp-1"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("read token export: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.userWriteToken, "prepare_export_profile", map[string]any{"profile_id": "p-exp-1"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("write token export: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "prepare_export_profile", map[string]any{"profile_id": "p-exp-1"})
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("admin token export: %+v %+v", tr, data)
	}
	if _, err := f.backend.PrepareExportProfile(ctx, mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: "t", Scopes: []string{mcpaccess.ScopeProfilesRead}}, "p-exp-1", ""); !errors.Is(err, mcptransport.ErrForbidden) {
		t.Fatalf("backend missing scope: %v", err)
	}
	var nilBackend mcptransport.NodeBackend
	if _, err := nilBackend.PrepareExportProfile(ctx, mcptransport.Principal{ActorID: "user-1", Role: "user", TokenID: "t", Scopes: []string{mcpaccess.ScopeProfilesExport}}, "p-exp-1", ""); !errors.Is(err, mcptransport.ErrUnavailable) {
		t.Fatalf("nil backend: %v", err)
	}

	audit := f.auditText()
	for _, want := range []string{
		"tool=prepare_export_profile",
		"mcp_tool_call|Error|tool=prepare_export_profile profile_id=p-exp-2 reason=conflict",
		"mcp_tool_call|Denied|tool=prepare_export_profile reason=invalid_arguments",
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{exportToken, f.userToken, f.userWriteToken, f.adminToken} {
		if strings.Contains(audit, secret) {
			t.Fatalf("token leaked in audit: %s", audit)
		}
	}
	events, err := f.accounts.Audit(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var authAudit strings.Builder
	for _, ev := range events {
		authAudit.WriteString(ev.Action + "|" + ev.Outcome + "|" + ev.Detail + "\n")
	}
	if !strings.Contains(authAudit.String(), "mcp_action_prepare|Allowed|") || strings.Contains(authAudit.String(), exportToken) {
		t.Fatalf("account audit: %s", authAudit.String())
	}
}

func syntheticExportPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		for y := 0; y < 8; y++ {
			img.Set(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMCPExportResourcesListReadConsumeAndIsolation(t *testing.T) {
	f := newMCPFixture(t)
	user1Token := mustIssueToken(t, f.accounts, "user-1", "export-1", []string{mcpaccess.ScopeProfilesExport}, 90*24*time.Hour, f.now)
	user2Token := mustIssueToken(t, f.accounts, "user-2", "export-2", []string{mcpaccess.ScopeProfilesExport}, 90*24*time.Hour, f.now)

	// initialize advertises resources alongside tools.
	env := decodeRPC(t, f.post(user1Token, rpcBody(t, 1, "initialize", map[string]any{})))
	var init struct {
		Capabilities map[string]any `json:"capabilities"`
	}
	if err := json.Unmarshal(env.Result, &init); err != nil {
		t.Fatal(err)
	}
	if _, ok := init.Capabilities["tools"]; !ok {
		t.Fatalf("missing tools capability: %+v", init.Capabilities)
	}
	if _, ok := init.Capabilities["resources"]; !ok {
		t.Fatalf("missing resources capability: %+v", init.Capabilities)
	}

	// Empty list is a JSON array, not null.
	env = decodeRPC(t, f.post(user1Token, rpcBody(t, 2, "resources/list", nil)))
	if env.Error != nil || string(env.Result) != `{"resources":[]}` {
		t.Fatalf("empty resources/list: %+v %s", env.Error, env.Result)
	}

	config1 := []byte("synthetic-export-config\n" + "vless" + "://synthetic@127.0.0.1:443\n")
	qr1 := syntheticExportPNG(t)
	id1, err := f.artifacts.Put(mcpaccess.ExportArtifactInput{
		ActorID: "user-1", ProfileID: "p-exp-1", Filename: "avari-p-exp-1.conf",
		Config: config1, QRPNG: qr1, Now: f.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	config2 := []byte("foreign-secret-config")
	id2, err := f.artifacts.Put(mcpaccess.ExportArtifactInput{
		ActorID: "user-2", ProfileID: "p-exp-2", Filename: "avari-p-exp-2.conf",
		Config: config2, Now: f.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Expired artifact is not listed.
	if _, err := f.artifacts.Put(mcpaccess.ExportArtifactInput{
		ActorID: "user-1", ProfileID: "p-exp-old", Filename: "avari-p-exp-old.conf",
		Config: []byte("expired-secret"), Now: f.now.Add(-10 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	// Artifact without QR for fallback read.
	noQRconfig := []byte("no-qr-config")
	noQR, err := f.artifacts.Put(mcpaccess.ExportArtifactInput{
		ActorID: "user-1", ProfileID: "p-exp-noqr", Filename: "avari-p-exp-noqr.conf",
		Config: noQRconfig, Now: f.now,
	})
	if err != nil {
		t.Fatal(err)
	}

	listEnv := decodeRPC(t, f.post(user1Token, rpcBody(t, 3, "resources/list", map[string]any{})))
	if listEnv.Error != nil {
		t.Fatalf("resources/list error: %+v", listEnv.Error)
	}
	var list struct {
		Resources []struct {
			URI         string `json:"uri"`
			Name        string `json:"name"`
			Description string `json:"description"`
			MIMEType    string `json:"mimeType"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(listEnv.Result, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Resources) != 2 {
		t.Fatalf("resources/list len=%d: %s", len(list.Resources), listEnv.Result)
	}
	found := map[string]bool{}
	for _, item := range list.Resources {
		found[item.URI] = true
		if item.Description != "Profile configuration file and QR code" || item.MIMEType != "application/octet-stream" {
			t.Fatalf("resource metadata: %+v", item)
		}
	}
	if !found["avari://exports/"+id1.ID] || !found["avari://exports/"+noQR.ID] {
		t.Fatalf("resource URIs: %+v", found)
	}
	if found["avari://exports/"+id2.ID] {
		t.Fatal("foreign artifact listed")
	}
	rawList := string(listEnv.Result)
	for _, forbidden := range []string{"synthetic-export-config", "vless://", "foreign-secret-config", "no-qr-config", base64.StdEncoding.EncodeToString(config1)} {
		if strings.Contains(rawList, forbidden) {
			t.Fatalf("resources/list leaked %q: %s", forbidden, rawList)
		}
	}
	// Foreign actor sees only their own artifact.
	foreignEnv := decodeRPC(t, f.post(user2Token, rpcBody(t, 4, "resources/list", map[string]any{})))
	if foreignEnv.Error != nil || !strings.Contains(string(foreignEnv.Result), id2.ID) || strings.Contains(string(foreignEnv.Result), id1.ID) {
		t.Fatalf("foreign list: %+v %s", foreignEnv.Error, foreignEnv.Result)
	}

	// Scope/role enforcement: read/write/admin tokens are forbidden and do not
	// consume artifacts.
	for _, token := range []string{f.userToken, f.userWriteToken, f.adminToken} {
		env = decodeRPC(t, f.post(token, rpcBody(t, 5, "resources/list", map[string]any{})))
		if env.Error == nil || env.Error.Code != -32003 || env.Error.Message != "forbidden" {
			t.Fatalf("forbidden list: %+v", env.Error)
		}
		env = decodeRPC(t, f.post(token, rpcBody(t, 6, "resources/read", map[string]any{"uri": "avari://exports/" + id1.ID})))
		if env.Error == nil || env.Error.Code != -32003 {
			t.Fatalf("forbidden read: %+v", env.Error)
		}
	}
	// Params validation.
	for _, params := range []any{
		map[string]any{"extra": true},
		map[string]any{"cursor": "next"},
		map[string]any{"cursor": 1},
		[]any{},
	} {
		env = decodeRPC(t, f.post(user1Token, rpcBody(t, 7, "resources/list", params)))
		if env.Error == nil || env.Error.Code != -32602 {
			t.Fatalf("invalid list params %+v: %+v", params, env.Error)
		}
	}
	for _, params := range []any{
		nil,
		map[string]any{},
		map[string]any{"uri": ""},
		map[string]any{"uri": "avari://exports/" + id1.ID, "extra": true},
		map[string]any{"uri": "avari://exports/bad id"},
		map[string]any{"uri": "https://example.invalid/x"},
		map[string]any{"uri": "avari://exports/id/extra"},
		map[string]any{"uri": "avari://exports/" + id1.ID + "#qr"},
	} {
		env = decodeRPC(t, f.post(user1Token, rpcBody(t, 8, "resources/read", params)))
		if env.Error == nil || env.Error.Code != -32602 {
			t.Fatalf("invalid read params %+v: %+v", params, env.Error)
		}
	}

	// Foreign actor cannot read or consume another actor's artifact.
	env = decodeRPC(t, f.post(user2Token, rpcBody(t, 9, "resources/read", map[string]any{"uri": "avari://exports/" + id1.ID})))
	if env.Error == nil || env.Error.Code != -32002 || env.Error.Message != "resource not found" {
		t.Fatalf("foreign read: %+v", env.Error)
	}
	// Owner reads once and gets file + decodable PNG QR.
	env = decodeRPC(t, f.post(user1Token, rpcBody(t, 10, "resources/read", map[string]any{"uri": "avari://exports/" + id1.ID})))
	if env.Error != nil {
		t.Fatalf("owner read: %+v", env.Error)
	}
	var contents struct {
		Contents []struct {
			URI      string `json:"uri"`
			MIMEType string `json:"mimeType"`
			Blob     string `json:"blob"`
			Text     string `json:"text"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(env.Result, &contents); err != nil {
		t.Fatal(err)
	}
	if len(contents.Contents) != 2 {
		t.Fatalf("contents len=%d: %s", len(contents.Contents), env.Result)
	}
	filePart := contents.Contents[0]
	if filePart.URI != "avari://exports/"+id1.ID || filePart.MIMEType != "application/octet-stream" || filePart.Text != "" {
		t.Fatalf("file content metadata: %+v", filePart)
	}
	fileBytes, err := base64.StdEncoding.DecodeString(filePart.Blob)
	if err != nil || !bytes.Equal(fileBytes, config1) {
		t.Fatalf("file bytes mismatch: %v %q", err, fileBytes)
	}
	qrPart := contents.Contents[1]
	if qrPart.URI != "avari://exports/"+id1.ID+"#qr" || qrPart.MIMEType != "image/png" || qrPart.Text != "" {
		t.Fatalf("qr content metadata: %+v", qrPart)
	}
	qrBytes, err := base64.StdEncoding.DecodeString(qrPart.Blob)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(qrBytes)); err != nil {
		t.Fatalf("decode QR PNG: %v", err)
	}
	rawRead := string(env.Result)
	for _, forbidden := range []string{"synthetic-export-config", "vless://"} {
		if strings.Contains(rawRead, forbidden) {
			t.Fatalf("resources/read leaked plaintext %q", forbidden)
		}
	}
	// Consumed artifact cannot be read again.
	env = decodeRPC(t, f.post(user1Token, rpcBody(t, 12, "resources/read", map[string]any{"uri": "avari://exports/" + id1.ID})))
	if env.Error == nil || env.Error.Code != -32002 {
		t.Fatalf("second read: %+v", env.Error)
	}
	// No-QR artifact returns only the file content.
	env = decodeRPC(t, f.post(user1Token, rpcBody(t, 13, "resources/read", map[string]any{"uri": "avari://exports/" + noQR.ID})))
	if env.Error != nil {
		t.Fatalf("no-qr read: %+v", env.Error)
	}
	var noQRContents struct {
		Contents []struct {
			URI  string `json:"uri"`
			Blob string `json:"blob"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(env.Result, &noQRContents); err != nil {
		t.Fatal(err)
	}
	if len(noQRContents.Contents) != 1 || noQRContents.Contents[0].Blob != base64.StdEncoding.EncodeToString(noQRconfig) {
		t.Fatalf("no-qr contents: %+v", noQRContents)
	}
	// Expired artifact is gone.
	env = decodeRPC(t, f.post(user1Token, rpcBody(t, 14, "resources/read", map[string]any{"uri": "avari://exports/" + id1.ID})))
	if env.Error == nil || env.Error.Code != -32002 {
		t.Fatalf("consumed/expired read: %+v", env.Error)
	}

	audit := f.auditText()
	for _, want := range []string{
		"mcp_resource_call|Allowed|method=resources/list",
		"mcp_resource_call|Denied|method=resources/list reason=forbidden",
		"mcp_resource_call|Denied|method=resources/read artifact_id=" + id1.ID + " reason=forbidden",
		"mcp_resource_call|Error|method=resources/read artifact_id=" + id1.ID + " reason=not_found",
		"mcp_resource_call|Allowed|method=resources/read artifact_id=" + id1.ID + " profile_id=p-exp-1",
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{user1Token, user2Token, "synthetic-export-config", "vless://", "foreign-secret-config", base64.StdEncoding.EncodeToString(config1)} {
		if strings.Contains(audit, secret) {
			t.Fatalf("resource audit leaked %q", secret)
		}
	}

	// The owner's other actor artifacts are untouched by foreign failures.
	if list := f.artifacts.List("user-2", f.now); len(list) != 1 || list[0].ID != id2.ID {
		t.Fatalf("user-2 artifact state: %+v", list)
	}
}
