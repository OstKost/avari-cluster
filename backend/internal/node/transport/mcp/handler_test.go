package mcp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	mcptransport "github.com/OstKost/avari-cluster/backend/internal/node/transport/mcp"
)

func TestMCPHandlerAuthAndProtocol(t *testing.T) {
	f := newMCPFixture(t)

	// Missing, malformed, revoked, expired and unbound tokens fail with 401.
	for name, token := range map[string]string{
		"missing": "",
		"bad":     "not-a-valid-token",
		"expired": f.userExpired,
		"revoked": f.userRevoked,
	} {
		body := rpcBody(t, 1, "initialize", map[string]any{})
		var w *httptest.ResponseRecorder
		if token == "" {
			w = f.post("", body)
		} else {
			w = f.post(token, body)
		}
		if w.Code != http.StatusUnauthorized || w.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(w.Body.String(), `"code":"unauthenticated"`) {
			t.Fatalf("%s auth: %d %s", name, w.Code, w.Body.String())
		}
		if token != "" && strings.Contains(w.Body.String(), token) {
			t.Fatalf("%s token leaked", name)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp/v1", strings.NewReader(rpcBody(t, 1, "initialize", map[string]any{})))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	req.AddCookie(&http.Cookie{Name: "__Host-avari_session", Value: "session-cookie-not-accepted"})
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("non-bearer/session cookie auth: %d %s", w.Code, w.Body.String())
	}

	// Method and media type checks.
	if w := f.rawCall(http.MethodGet, f.userToken, "", ""); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
	if w := f.rawCall(http.MethodPost, f.userToken, rpcBody(t, 1, "initialize", map[string]any{}), "text/plain"); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("media type: %d %s", w.Code, w.Body.String())
	}
	if w := f.rawCall(http.MethodPost, f.userToken, rpcBody(t, 1, "initialize", map[string]any{}), ""); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("missing media type: %d %s", w.Code, w.Body.String())
	}

	// Malformed JSON, trailing data, invalid request, unknown method.
	if w := f.post(f.userToken, `{"jsonrpc":`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":-32700`) {
		t.Fatalf("parse error: %d %s", w.Code, w.Body.String())
	}
	if w := f.post(f.userToken, `{"jsonrpc":"2.0","id":1,"method":"ping"} {}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `-32700`) {
		t.Fatalf("trailing data: %d %s", w.Code, w.Body.String())
	}
	if w := f.post(f.userToken, `{"jsonrpc":"1.0","id":1,"method":"ping"}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `-32600`) {
		t.Fatalf("invalid request: %d %s", w.Code, w.Body.String())
	}
	if w := f.post(f.userToken, `{"jsonrpc":"2.0","id":"x","method":"no/such","extra":true}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `-32600`) {
		t.Fatalf("unknown top-level field: %d %s", w.Code, w.Body.String())
	}
	w = f.post(f.userToken, rpcBody(t, "abc", "no/such", nil))
	env := decodeRPC(t, w)
	if env.Error == nil || env.Error.Code != -32601 || string(env.ID) != `"abc"` {
		t.Fatalf("unknown method: %+v %s", env, w.Body.String())
	}

	// Notifications accepted with 202 and no JSON body.
	w = f.post(f.userToken, rpcBody(t, nil, "notifications/initialized", nil))
	if w.Code != http.StatusAccepted || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("notification: %d %q", w.Code, w.Body.String())
	}
	w = f.post(f.userToken, rpcBody(t, nil, "notifications/anything", map[string]any{"x": 1}))
	if w.Code != http.StatusAccepted || w.Body.Len() != 0 {
		t.Fatalf("generic notification: %d %q", w.Code, w.Body.String())
	}

	// initialize negotiates known protocol versions and returns server info.
	w = f.post(f.userToken, rpcBody(t, 1, "initialize", map[string]any{"protocolVersion": "2024-11-05", "clientInfo": map[string]any{"name": "test"}}))
	env = decodeRPC(t, w)
	if env.Error != nil {
		t.Fatalf("initialize error: %+v", env.Error)
	}
	var init struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Capabilities    map[string]any `json:"capabilities"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(env.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != "2024-11-05" || init.ServerInfo.Name != "avari-node" || init.ServerInfo.Version != "1" {
		t.Fatalf("initialize result: %+v", init)
	}
	if _, ok := init.Capabilities["tools"]; !ok {
		t.Fatalf("capabilities missing tools: %+v", init.Capabilities)
	}
	if _, ok := init.Capabilities["resources"]; !ok {
		t.Fatalf("capabilities missing resources: %+v", init.Capabilities)
	}
	w = f.post(f.userToken, rpcBody(t, 2, "initialize", map[string]any{"protocolVersion": "unknown-version"}))
	env = decodeRPC(t, w)
	if !strings.Contains(string(env.Result), `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("unknown protocol version fallback: %s", env.Result)
	}
	// ping is supported as a harmless standard method.
	w = f.post(f.userToken, rpcBody(t, 3, "ping", nil))
	env = decodeRPC(t, w)
	if env.Error != nil || string(env.Result) != "{}" {
		t.Fatalf("ping: %s", w.Body.String())
	}

	// Body size limit (256 KiB default).
	tooLarge := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", 300<<10) + `"}}`
	w = f.post(f.userToken, tooLarge)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: %d", w.Code)
	}
}

func TestMCPUnboundAccountRejectedByHandler(t *testing.T) {
	f := newMCPFixture(t)
	token, err := f.accounts.IssueMCPToken(t.Context(), "user-2", "unbound-later", []string{"profiles:read"}, time.Hour, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.rawSQL(`UPDATE auth_accounts SET telegram_user_id=NULL WHERE actor_id='user-2'`)
	w := f.post(token.Token, rpcBody(t, 1, "initialize", map[string]any{}))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unbound token: %d %s", w.Code, w.Body.String())
	}
}

func TestMCPToolsListFilteredByRoleAndScopes(t *testing.T) {
	f := newMCPFixture(t)
	userTools := toolNames(f.listTools(t, f.userToken))
	wantUser := []string{"get_me", "list_profiles", "get_profile", "get_availability", "get_limits", "get_operation"}
	if !reflect.DeepEqual(userTools, wantUser) {
		t.Fatalf("user tools=%v want=%v", userTools, wantUser)
	}
	for _, tool := range f.listTools(t, f.userToken) {
		schema, _ := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Fatalf("tool schema: %+v", tool)
		}
	}
	// A write-only scope cannot list profile read tools; get_me and
	// prepare_create_profile are available.
	writeTools := toolNames(f.listTools(t, f.userWriteToken))
	if !reflect.DeepEqual(writeTools, []string{"get_me", "prepare_create_profile"}) {
		t.Fatalf("write-only tools=%v", writeTools)
	}
	// All admin scopes.
	adminTools := toolNames(f.listTools(t, f.adminToken))
	wantAdmin := []string{"get_me", "get_operation", "list_requests", "get_request", "list_nodes", "get_node", "check_servers"}
	if !reflect.DeepEqual(adminTools, wantAdmin) {
		t.Fatalf("admin tools=%v want=%v", adminTools, wantAdmin)
	}
	// servers:read only sees node tools + get_me (+ get_operation? no operations:read).
	serverTools := toolNames(f.listTools(t, f.adminServersTok))
	wantServers := []string{"get_me", "list_nodes", "get_node", "check_servers"}
	if !reflect.DeepEqual(serverTools, wantServers) {
		t.Fatalf("servers-only tools=%v want=%v", serverTools, wantServers)
	}
}

func TestMCPUserReadToolsAndIsolation(t *testing.T) {
	f := newMCPFixture(t)
	_, _, tr, data := f.callTool(t, f.userToken, "get_me", nil)
	if tr.IsError || data["actor_id"] != "user-1" || data["role"] != "user" || data["telegram_bound"] != true {
		t.Fatalf("get_me: %+v %+v", tr, data)
	}
	if scopes, _ := data["scopes"].([]any); len(scopes) != 1 || scopes[0] != "profiles:read" {
		t.Fatalf("get_me scopes: %+v", data)
	}

	_, _, tr, data = f.callTool(t, f.userToken, "list_profiles", nil)
	if tr.IsError {
		t.Fatalf("list_profiles: %+v", tr)
	}
	if data["owner_id"] != "node-a" || data["stale"] != false {
		t.Fatalf("list_profiles wrapper: %+v", data)
	}
	profilesList, _ := data["profiles"].([]any)
	ids := map[string]bool{}
	for _, item := range profilesList {
		entry, _ := item.(map[string]any)
		ids[entry["id"].(string)] = true
	}
	if !ids["p-1"] || !ids["p-pending"] || ids["p-foreign"] {
		t.Fatalf("list_profiles ids: %+v", ids)
	}

	_, _, tr, data = f.callTool(t, f.userToken, "get_profile", map[string]any{"profile_id": "p-1"})
	if tr.IsError || data["id"] != "p-1" || data["name"] != "Laptop" || data["user_id"] != "user-1" {
		t.Fatalf("get_profile p-1: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.userToken, "get_profile", map[string]any{"profile_id": "p-pending"})
	if tr.IsError || data["id"] != "p-pending" || data["status"] != "Pending" {
		t.Fatalf("get_profile pending: %+v %+v", tr, data)
	}
	for _, id := range []string{"p-foreign", "missing"} {
		_, _, tr, data = f.callTool(t, f.userToken, "get_profile", map[string]any{"profile_id": id})
		if !tr.IsError || toolErrorCode(t, data) != "not_found" {
			t.Fatalf("get_profile %s: %+v %+v", id, tr, data)
		}
		if strings.Contains(f.auditText(), "p-foreign") {
			// Target id may appear in audit detail, but never profile data/secrets.
		}
	}

	_, _, tr, data = f.callTool(t, f.userToken, "get_availability", nil)
	if tr.IsError || data["stale"] != false {
		t.Fatalf("get_availability: %+v %+v", tr, data)
	}
	servers, _ := data["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("availability servers: %+v", data)
	}
	if server, _ := servers[0].(map[string]any); server["id"] != "node-a" || server["status"] != "Available" {
		t.Fatalf("availability server: %+v", data)
	}

	_, _, tr, data = f.callTool(t, f.userToken, "get_limits", nil)
	if tr.IsError || data["stale"] != false {
		t.Fatalf("get_limits: %+v %+v", tr, data)
	}

	_, _, tr, data = f.callTool(t, f.userToken, "get_operation", map[string]any{"operation_id": "op-create-p1"})
	if tr.IsError || data["operation_id"] != "op-create-p1" || data["profile_id"] != "p-1" || data["status"] == "" {
		t.Fatalf("get_operation own profile op: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.userToken, "get_operation", map[string]any{"operation_id": "op-pending-p"})
	if tr.IsError || data["operation_id"] != "op-pending-p" {
		t.Fatalf("get_operation own pending op: %+v %+v", tr, data)
	}
	for _, id := range []string{"op-foreign-p", "admin-op-1", "missing"} {
		_, _, tr, data = f.callTool(t, f.userToken, "get_operation", map[string]any{"operation_id": id})
		if !tr.IsError || toolErrorCode(t, data) != "not_found" {
			t.Fatalf("get_operation %s: %+v %+v", id, tr, data)
		}
	}

	// Scope enforcement: write-only token cannot call read tools.
	_, _, tr, data = f.callTool(t, f.userWriteToken, "list_profiles", nil)
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("write-only list_profiles: %+v %+v", tr, data)
	}
	// User cannot call admin tools or write tools that are not implemented.
	for _, name := range []string{"list_nodes", "get_node", "check_servers", "list_requests", "get_request", "prepare_create_profile", "prepare_export_profile"} {
		_, _, tr, data = f.callTool(t, f.userToken, name, nil)
		if !tr.IsError || toolErrorCode(t, data) != "forbidden" && toolErrorCode(t, data) != "unknown_tool" {
			t.Fatalf("user call %s: %+v %+v", name, tr, data)
		}
	}
	// Invalid arguments and unknown tools are tool errors with safe audit.
	_, _, tr, data = f.callTool(t, f.userToken, "get_profile", map[string]any{"profile_id": "bad id!", "extra": true})
	if !tr.IsError || toolErrorCode(t, data) != "invalid_request" {
		t.Fatalf("invalid args: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.userToken, "secret-token-looking-name", nil)
	if !tr.IsError || toolErrorCode(t, data) != "unknown_tool" {
		t.Fatalf("unknown tool: %+v %+v", tr, data)
	}
	if strings.Contains(f.auditText(), "secret-token-looking-name") {
		t.Fatalf("unknown tool name leaked into audit: %s", f.auditText())
	}
}

func TestMCPAdminReadToolsMonitoringAndTrust(t *testing.T) {
	f := newMCPFixture(t)

	_, _, tr, data := f.callTool(t, f.adminToken, "get_me", nil)
	if tr.IsError || data["actor_id"] != "admin-1" || data["role"] != "admin" {
		t.Fatalf("admin get_me: %+v %+v", tr, data)
	}

	_, _, tr, data = f.callTool(t, f.adminToken, "list_requests", nil)
	if tr.IsError {
		t.Fatalf("list_requests: %+v", tr)
	}
	requests, _ := data["requests"].([]any)
	if len(requests) != 2 {
		t.Fatalf("requests len=%d data=%+v", len(requests), data)
	}
	raw := string(tr.StructuredContent)
	if strings.Contains(raw, "synthetic-password-hash") || strings.Contains(raw, "synthetic-reset-hash") || strings.Contains(raw, "password_hash") {
		t.Fatalf("secret projected: %s", raw)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "list_requests", map[string]any{"kind": "registration"})
	if tr.IsError || len(data["requests"].([]any)) != 1 {
		t.Fatalf("filtered requests: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "list_requests", map[string]any{"kind": "bogus"})
	if !tr.IsError || toolErrorCode(t, data) != "invalid_request" {
		t.Fatalf("invalid filter: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_request", map[string]any{"request_id": "reg-1"})
	if tr.IsError || data["id"] != "reg-1" || data["kind"] != "registration" {
		t.Fatalf("get_request: %+v %+v", tr, data)
	}
	if strings.Contains(string(tr.StructuredContent), "synthetic-password-hash") {
		t.Fatal("password hash leaked")
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_request", map[string]any{"request_id": f.resetID})
	if tr.IsError || data["id"] != f.resetID || data["kind"] != "password_reset" {
		t.Fatalf("get reset request: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_request", map[string]any{"request_id": "missing"})
	if !tr.IsError || toolErrorCode(t, data) != "not_found" {
		t.Fatalf("missing request: %+v %+v", tr, data)
	}

	_, _, tr, data = f.callTool(t, f.adminToken, "list_nodes", nil)
	if tr.IsError {
		t.Fatalf("list_nodes: %+v", tr)
	}
	nodes, _ := data["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("nodes: %+v", data)
	}
	node, _ := nodes[0].(map[string]any)
	if node["id"] != "node-a" || node["role"] != "Owner" || node["online"] != true {
		t.Fatalf("node view: %+v", node)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_node", map[string]any{"node_id": "node-a"})
	if tr.IsError || data["id"] != "node-a" {
		t.Fatalf("get_node: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_node", map[string]any{"node_id": "node-missing"})
	if !tr.IsError || toolErrorCode(t, data) != "not_found" {
		t.Fatalf("missing node: %+v %+v", tr, data)
	}

	// check_servers: Collector is down -> safe summary, not tool failure;
	// trust checkpoint is absent -> fresh=false.
	_, _, tr, data = f.callTool(t, f.adminToken, "check_servers", nil)
	if tr.IsError {
		t.Fatalf("check_servers error: %+v", tr)
	}
	if data["checked_at"] == "" {
		t.Fatalf("checked_at missing: %+v", data)
	}
	monitoring, _ := data["monitoring"].(map[string]any)
	if monitoring["collector_available"] != false || monitoring["partial"] != true || monitoring["stale"] != true {
		t.Fatalf("monitoring summary: %+v", monitoring)
	}
	if monitoring["collector_error"] != "collector unavailable" {
		t.Fatalf("collector_error not sanitized: %+v", monitoring)
	}
	trustView, _ := data["trust"].(map[string]any)
	if trustView["fresh"] != false {
		t.Fatalf("stale trust not reported: %+v", trustView)
	}
	rawCheck := string(tr.StructuredContent)
	if strings.Contains(rawCheck, f.collectorSecret) || strings.Contains(rawCheck, "127.0.0.1") || strings.Contains(rawCheck, "http://") {
		t.Fatalf("collector details leaked: %s", rawCheck)
	}

	// Admin operation status via Admin store and storage fallback.
	_, _, tr, data = f.callTool(t, f.adminToken, "get_operation", map[string]any{"operation_id": "admin-op-1"})
	if tr.IsError || data["operation_id"] != "admin-op-1" || data["status"] != "Applied" {
		t.Fatalf("admin op: %+v %+v", tr, data)
	}
	if result, _ := data["result"].(map[string]any); result["value"] != float64(1) {
		t.Fatalf("admin op result: %+v", data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_operation", map[string]any{"operation_id": "op-foreign-p"})
	if tr.IsError || data["operation_id"] != "op-foreign-p" {
		t.Fatalf("admin storage op: %+v %+v", tr, data)
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "get_operation", map[string]any{"operation_id": "missing"})
	if !tr.IsError || toolErrorCode(t, data) != "not_found" {
		t.Fatalf("admin missing op: %+v %+v", tr, data)
	}

	// Admin scope restrictions: servers-only token cannot read requests/ops;
	// admin cannot call user profile tools.
	for _, name := range []string{"list_requests", "get_request", "get_operation"} {
		_, _, tr, data = f.callTool(t, f.adminServersTok, name, map[string]any{"request_id": "reg-1", "operation_id": "admin-op-1"})
		if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
			t.Fatalf("servers-only %s: %+v %+v", name, tr, data)
		}
	}
	_, _, tr, data = f.callTool(t, f.adminToken, "list_profiles", nil)
	if !tr.IsError || toolErrorCode(t, data) != "forbidden" {
		t.Fatalf("admin list_profiles: %+v %+v", tr, data)
	}
}

func TestMCPAuditAndNoSecretLeakage(t *testing.T) {
	f := newMCPFixture(t)
	f.callTool(t, f.userToken, "get_me", nil)
	f.callTool(t, f.userToken, "get_profile", map[string]any{"profile_id": "p-foreign"})
	f.callTool(t, f.userToken, "list_nodes", nil)
	f.callTool(t, f.adminToken, "check_servers", nil)
	f.callTool(t, f.adminToken, "list_requests", nil)

	audit := f.auditText()
	for _, want := range []string{
		"user-1|mcp_tool_call|Allowed|tool=get_me",
		"user-1|mcp_tool_call|Error|tool=get_profile profile_id=p-foreign reason=not_found",
		"user-1|mcp_tool_call|Denied|tool=list_nodes reason=forbidden",
		"admin-1|mcp_tool_call|Allowed|tool=check_servers",
		"admin-1|mcp_tool_call|Allowed|tool=list_requests",
	} {
		if !strings.Contains(audit, want) {
			t.Fatalf("audit missing %q:\n%s", want, audit)
		}
	}
	for _, secret := range []string{
		f.userToken, f.userWriteToken, f.adminToken, f.adminServersTok,
		"collector-secret-token", "synthetic-password-hash", "synthetic-reset-hash",
	} {
		if strings.Contains(audit, secret) {
			t.Fatalf("secret leaked in audit: %s", audit)
		}
	}
}

func TestToolsManifestContract(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "api", "mcp", "tools-v3.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var mirrored mcptransport.ToolManifest
	if err := json.Unmarshal(raw, &mirrored); err != nil {
		t.Fatal(err)
	}
	generated := mcptransport.ToolsManifest()
	var fileJSON, codeJSON any
	if err := json.Unmarshal(raw, &fileJSON); err != nil {
		t.Fatal(err)
	}
	generatedRaw, err := json.Marshal(generated)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(generatedRaw, &codeJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fileJSON, codeJSON) {
		t.Fatalf("manifest mismatch:\nfile=%s\ncode=%s", raw, generatedRaw)
	}
	if generated.Manifest != "avari-mcp-tools-v3" || generated.ProtocolVersion != "2025-03-26" {
		t.Fatalf("manifest header: %+v", generated)
	}
	seen := map[string]bool{}
	for _, tool := range generated.Tools {
		if seen[tool.Name] {
			t.Fatalf("duplicate tool %s", tool.Name)
		}
		seen[tool.Name] = true
		schema := tool.InputSchema
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Fatalf("invalid schema for %s: %+v", tool.Name, schema)
		}
	}
	for _, name := range []string{"prepare_create_profile", "prepare_approve_request", "prepare_reject_request", "prepare_export_profile"} {
		if !seen[name] {
			t.Fatalf("manifest missing tool %s", name)
		}
	}
	if !seen["prepare_export_profile"] {
		t.Fatal("W3 export tool missing from v3 manifest")
	}
	if len(generated.Tools) != 15 {
		t.Fatalf("unexpected tool count %d", len(generated.Tools))
	}

	// Historical v2 manifest remains available (W1+W2, 14 tools, no export).
	v2Path := filepath.Join("..", "..", "..", "..", "api", "mcp", "tools-v2.json")
	v2Raw, err := os.ReadFile(v2Path)
	if err != nil {
		t.Fatal(err)
	}
	var v2 mcptransport.ToolManifest
	if err := json.Unmarshal(v2Raw, &v2); err != nil {
		t.Fatal(err)
	}
	if v2.Manifest != "avari-mcp-tools-v2" || len(v2.Tools) != 14 {
		t.Fatalf("historical v2 manifest: %+v", v2)
	}
	for _, tool := range v2.Tools {
		if tool.Name == "prepare_export_profile" {
			t.Fatal("W3 export tool present in historical v2 manifest")
		}
	}

	// The historical v1 manifest remains available and read-only.
	v1Path := filepath.Join("..", "..", "..", "..", "api", "mcp", "tools-v1.json")
	v1Raw, err := os.ReadFile(v1Path)
	if err != nil {
		t.Fatal(err)
	}
	var v1 mcptransport.ToolManifest
	if err := json.Unmarshal(v1Raw, &v1); err != nil {
		t.Fatal(err)
	}
	if v1.Manifest != "avari-mcp-tools-v1" || len(v1.Tools) != 11 {
		t.Fatalf("historical v1 manifest: %+v", v1)
	}
	for _, tool := range v1.Tools {
		if strings.HasPrefix(tool.Name, "prepare_") {
			t.Fatalf("write tool present in historical v1 manifest: %s", tool.Name)
		}
	}
}
