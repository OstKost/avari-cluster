package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeGate struct {
	mu         sync.Mutex
	token      string
	mieruUsers map[string]string
	awgClients map[string]bool
	vless      map[string]bool
	failAdd    map[string]bool
	hangAdd    map[string]bool
	lastBundle map[string]any
	server     *httptest.Server
}

func newFakeGate(t *testing.T) *fakeGate {
	t.Helper()
	g := &fakeGate{
		token:      "gate-secret-token",
		mieruUsers: map[string]string{},
		awgClients: map[string]bool{},
		vless:      map[string]bool{},
		failAdd:    map[string]bool{},
		hangAdd:    map[string]bool{},
	}
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+g.token {
			writeGateTestError(w, http.StatusUnauthorized, "UNAUTHORIZED", "bad token")
			return false
		}
		return true
	}
	writeGate := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	readJSON := func(r *http.Request, dst any) bool {
		return json.NewDecoder(r.Body).Decode(dst) == nil
	}
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		writeGate(w, 200, map[string]any{
			"os":                map[string]any{"name": "linux", "version": "13", "arch": "arm64", "systemd": true, "public_ip": "203.0.113.10"},
			"avari_server_gate": map[string]any{"version": "1.1.5", "commit": "abc", "uptime_seconds": 120},
			"mita":              map[string]any{"installed": true, "systemd_active": true, "proxy_running": true, "daemon_running": true, "port": 28443, "users_count": len(g.mieruUsers), "version": "3.38.0"},
			"hysteria":          map[string]any{"installed": true, "configured": true, "systemd_active": true, "port": 8443, "has_cert": true},
			"amneziawg":         map[string]any{"installed": true, "systemd_active": true, "interface": "awg0", "port": 51820, "protocol": "3.1", "peers_observed": true, "clients_count": len(g.awgClients), "install_phase": "installed"},
			"vless":             map[string]any{"installed": true, "configured": true, "systemd_active": true, "port": 443, "sni": "moria.example", "version": "26.11.9", "public_key": "pub"},
		})
	})
	mux.HandleFunc("GET /v1/capabilities", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		writeGate(w, 200, map[string]any{"awg_direct_clients": 1, "cascade": 1, "hysteria_http_auth": 1, "vless_clients": 1, "vless_empty_clients": 1})
	})
	mux.HandleFunc("GET /v1/cascades", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		writeGate(w, 200, map[string]any{"generation": 2, "cascades": []any{map[string]any{"protocol": "mieru", "version": 2, "phase": "active", "active_exit": "exit-a"}}})
	})
	mux.HandleFunc("PATCH /v1/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		name := r.PathValue("name")
		var req struct{ Password string }
		if !readJSON(r, &req) || req.Password == "" {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if _, ok := g.mieruUsers[name]; !ok {
			writeGateTestError(w, 404, "NOT_FOUND", "missing")
			return
		}
		g.mieruUsers[name] = req.Password
		writeGate(w, 200, map[string]any{"success": true, "name": name, "revision": "rev"})
	})
	for _, path := range []string{"/v1/service", "/v1/hysteria/service", "/v1/amneziawg/service", "/v1/vless/service"} {
		path := path
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if !auth(w, r) {
				return
			}
			var req struct{ Action string }
			if !readJSON(r, &req) || (req.Action != "start" && req.Action != "stop" && req.Action != "restart") {
				writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
				return
			}
			writeGate(w, 200, map[string]any{"success": true, "action": req.Action, "message": "done"})
		})
	}
	mux.HandleFunc("PUT /v1/cascades/{protocol}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req map[string]any
		if !readJSON(r, &req) || req["operation_id"] == nil {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		writeGate(w, 200, map[string]any{"protocol": r.PathValue("protocol"), "version": req["version"], "phase": "configured"})
	})
	for _, action := range []string{"switch", "block", "refresh"} {
		action := action
		mux.HandleFunc("POST /v1/cascades/{protocol}/"+action, func(w http.ResponseWriter, r *http.Request) {
			if !auth(w, r) {
				return
			}
			var req map[string]any
			if !readJSON(r, &req) || req["operation_id"] == nil {
				writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
				return
			}
			writeGate(w, 200, map[string]any{"protocol": r.PathValue("protocol"), "action": action, "phase": "active"})
		})
	}
	mux.HandleFunc("GET /v1/users", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		users := []map[string]any{}
		for name := range g.mieruUsers {
			users = append(users, map[string]any{"name": name})
		}
		writeGate(w, 200, map[string]any{"users": users})
	})
	mux.HandleFunc("POST /v1/users", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req struct{ Name, Password string }
		if !readJSON(r, &req) || req.Name == "" || req.Password == "" {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.failAdd["mieru"] {
			writeGateTestError(w, 500, "ADD_USER_FAILED", "synthetic")
			return
		}
		if _, exists := g.mieruUsers[req.Name]; exists {
			writeGateTestError(w, 409, "USER_EXISTS", "exists")
			return
		}
		g.mieruUsers[req.Name] = req.Password
		writeGate(w, 201, map[string]any{"success": true, "name": req.Name, "revision": "rev"})
	})
	mux.HandleFunc("DELETE /v1/users/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		name := r.PathValue("name")
		g.mu.Lock()
		defer g.mu.Unlock()
		if _, ok := g.mieruUsers[name]; !ok {
			writeGateTestError(w, 404, "NOT_FOUND", "missing")
			return
		}
		delete(g.mieruUsers, name)
		writeGate(w, 200, map[string]any{"success": true, "name": name, "revision": "rev"})
	})
	mux.HandleFunc("GET /v1/amneziawg/clients", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		names := []string{}
		for name := range g.awgClients {
			names = append(names, name)
		}
		writeGate(w, 200, map[string]any{"clients": names})
	})
	mux.HandleFunc("POST /v1/amneziawg/clients", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req struct{ Name string }
		if !readJSON(r, &req) || req.Name == "" {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		g.mu.Lock()
		hang := g.hangAdd["awg"]
		fail := g.failAdd["awg"]
		g.mu.Unlock()
		if hang {
			<-r.Context().Done()
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if fail {
			writeGateTestError(w, 500, "AWG_CLIENT_OPERATION_FAILED", "synthetic")
			return
		}
		g.awgClients[req.Name] = true
		writeGate(w, 200, map[string]any{"name": req.Name, "config_content": "[Interface]"})
	})
	mux.HandleFunc("DELETE /v1/amneziawg/clients/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		name := r.PathValue("name")
		g.mu.Lock()
		defer g.mu.Unlock()
		if !g.awgClients[name] {
			writeGateTestError(w, 404, "CLIENT_NOT_FOUND", "missing")
			return
		}
		delete(g.awgClients, name)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/vless/clients", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		names := []string{}
		for name := range g.vless {
			names = append(names, name)
		}
		writeGate(w, 200, map[string]any{"clients": names})
	})
	mux.HandleFunc("POST /v1/vless/clients", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req struct{ Name string }
		if !readJSON(r, &req) || req.Name == "" {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.failAdd["vless"] {
			writeGateTestError(w, 400, "VLESS_CLIENT_FAILED", "synthetic")
			return
		}
		g.vless[req.Name] = true
		writeGate(w, 201, map[string]any{"name": req.Name, "uuid": "00000000-0000-4000-8000-000000000001", "port": 443, "public_key": "pub", "short_id": "abcd", "sni": "moria.example", "flow": "xtls-rprx-vision", "fingerprint": "chrome"})
	})
	mux.HandleFunc("DELETE /v1/vless/clients/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		name := r.PathValue("name")
		g.mu.Lock()
		defer g.mu.Unlock()
		if !g.vless[name] {
			writeGateTestError(w, 404, "NOT_FOUND", "missing")
			return
		}
		delete(g.vless, name)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/profiles/export-bundle", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req struct {
			Username   string `json:"username"`
			Password   string `json:"password"`
			ServerHost string `json:"server_host"`
		}
		if !readJSON(r, &req) || req.Username == "" || req.Password == "" {
			writeGateTestError(w, 400, "INVALID_ARGUMENT", "invalid")
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.mieruUsers[req.Username] == "" {
			writeGateTestError(w, 404, "NOT_FOUND", "missing")
			return
		}
		if g.mieruUsers[req.Username] != req.Password {
			writeGateTestError(w, 401, "INVALID_CREDENTIALS", "bad password")
			return
		}
		bundle := map[string]any{
			"version":             1,
			"selected_profile_id": "mieru-" + req.Username,
			"profiles": []any{
				map[string]any{
					"id": "mieru-" + req.Username, "name": req.Username + " (Mieru)",
					"profile": map[string]any{"server": req.ServerHost, "server_port": 28443, "protocol_type": "mieru", "username": req.Username, "password": req.Password},
				},
				map[string]any{
					"id": "hy2-" + req.Username, "name": req.Username + " (Hysteria 2)",
					"profile": map[string]any{"server": req.ServerHost, "server_port": 8443, "protocol_type": "hysteria2", "password": req.Password, "sni": "bing.com", "insecure": true},
				},
				map[string]any{
					"id": "awg-" + req.Username, "name": req.Username + " (AmneziaWG)",
					"profile": map[string]any{"server": req.ServerHost, "protocol_type": "amnezia_wg", "config_text": "[Interface]\nPrivateKey = key\n\n[Peer]\nEndpoint = 203.0.113.10:51820\nAllowedIPs = 0.0.0.0/0"},
				},
				map[string]any{
					"id": "vless-" + req.Username, "name": req.Username + " (VLESS)",
					"profile": map[string]any{"server": "203.0.113.10", "server_port": 443, "protocol_type": "vless", "uuid": "00000000-0000-4000-8000-000000000001"},
				},
			},
			"settings": map[string]any{"auto_switch": true},
		}
		g.lastBundle = bundle
		writeGate(w, 200, bundle)
	})
	g.server = httptest.NewServer(mux)
	t.Cleanup(g.server.Close)
	return g
}

func writeGateTestError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

func writeSecretFile(t *testing.T, dir, name, value string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

type testEnv struct {
	svc           *Service
	server        *httptest.Server
	cfg           Config
	gate          *fakeGate
	dir           string
	adminPassword string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	gate := newFakeGate(t)
	tokenFile := writeSecretFile(t, dir, "gate.token", gate.token)
	adminPassword := strings.Repeat("a", 16)
	passwordFile := writeSecretFile(t, dir, "admin.password", adminPassword)
	cfg := Config{
		Listen:            "127.0.0.1:0",
		AdminPasswordFile: passwordFile,
		StateFile:         filepath.Join(dir, "state.json"),
		AllowedOrigins:    []string{"https://admin.example"},
		EntryNode:         "entry-a",
		TimeoutSeconds:    2,
		Nodes: []NodeConfig{
			{ID: "entry-a", Role: "entry", GateURL: gate.server.URL, TokenFile: tokenFile, ServerHost: "moria.example"},
			{ID: "exit-b", Role: "exit", GateURL: gate.server.URL, TokenFile: tokenFile, ServerHost: "exit-b.example"},
		},
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(svc.Handler())
	t.Cleanup(server.Close)
	return &testEnv{svc: svc, server: server, cfg: cfg, gate: gate, dir: dir, adminPassword: adminPassword}
}

func (e *testEnv) request(t *testing.T, method, path, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func (e *testEnv) login(t *testing.T) string {
	t.Helper()
	resp, data := e.request(t, "POST", "/api/v1/auth/login", "", map[string]string{"password": e.adminPassword})
	if resp.StatusCode != 200 {
		t.Fatalf("login %d %s", resp.StatusCode, data)
	}
	var out struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" || out.ExpiresAt == "" {
		t.Fatalf("login response %s %v", data, err)
	}
	return out.Token
}

func TestAuthNodesAndCascades(t *testing.T) {
	env := newTestEnv(t)
	resp, _ := env.request(t, "GET", "/api/v1/nodes", "", nil)
	if resp.StatusCode != 401 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unauthorized nodes: %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "POST", "/api/v1/auth/login", "", map[string]string{"password": strings.Repeat("w", 16)})
	if resp.StatusCode != 401 {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	token := env.login(t)
	req, _ := http.NewRequest("GET", env.server.URL+"/api/v1/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "https://admin.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var nodes struct {
		Nodes []nodeView `json:"nodes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&nodes); err != nil {
		t.Fatal(err)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "https://admin.example" {
		t.Fatal("missing CORS header")
	}
	if len(nodes.Nodes) != 2 || !nodes.Nodes[0].Online || !nodes.Nodes[1].Online {
		t.Fatalf("nodes %+v", nodes.Nodes)
	}
	if strings.Join(nodes.Nodes[0].Protocols, ",") != "mieru,hy2,awg,vless" {
		t.Fatalf("protocols %+v", nodes.Nodes[0].Protocols)
	}
	if nodes.Nodes[0].Capabilities == nil || nodes.Nodes[0].Capabilities.Cascade != 1 {
		t.Fatalf("capabilities %+v", nodes.Nodes[0])
	}
	if nodes.Nodes[0].Access != "public" || nodes.Nodes[1].Access != "public" {
		t.Fatalf("default access %+v", nodes.Nodes)
	}
	resp, data := env.request(t, "GET", "/api/v1/nodes/entry-a", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"active_exit":"exit-a"`)) || !bytes.Contains(data, []byte(`"generation":2`)) {
		t.Fatalf("node detail %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "GET", "/api/v1/nodes/entry-a/cascades", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"cascades"`)) {
		t.Fatalf("cascades %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "POST", "/api/v1/auth/logout", token, nil)
	if resp.StatusCode != 204 {
		t.Fatalf("logout %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "GET", "/api/v1/nodes", token, nil)
	if resp.StatusCode != 401 {
		t.Fatalf("session not revoked: %d", resp.StatusCode)
	}
}

func TestFixedTokenAndOfflineNode(t *testing.T) {
	dir := t.TempDir()
	gate := newFakeGate(t)
	tokenFile := writeSecretFile(t, dir, "gate.token", gate.token)
	adminToken := writeSecretFile(t, dir, "admin.token", "fixed-admin-token")
	badToken := writeSecretFile(t, dir, "bad.token", "wrong-gate-token")
	cfg := Config{
		AdminTokenFile: adminToken,
		StateFile:      filepath.Join(dir, "state.json"),
		EntryNode:      "entry",
		TimeoutSeconds: 1,
		Nodes: []NodeConfig{
			{ID: "entry", Role: "entry", GateURL: gate.server.URL, TokenFile: tokenFile},
			{ID: "exit", Role: "exit", GateURL: gate.server.URL, TokenFile: badToken},
		},
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(svc.Handler())
	defer server.Close()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1/nodes", nil)
	req.Header.Set("Authorization", "Bearer fixed-admin-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var nodes struct {
		Nodes []nodeView `json:"nodes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&nodes); err != nil {
		t.Fatal(err)
	}
	if !nodes.Nodes[0].Online || nodes.Nodes[1].Online || nodes.Nodes[1].Error == "" || strings.Contains(nodes.Nodes[1].Error, "wrong-gate-token") {
		t.Fatalf("offline node view %+v", nodes.Nodes)
	}
}

func TestUsersLifecycleExportAndRevocation(t *testing.T) {
	env := newTestEnv(t)
	token := env.login(t)
	alicePassword := strings.Repeat("b", 16)
	otherPassword := strings.Repeat("c", 16)
	wrongPassword := strings.Repeat("d", 16)
	resp, data := env.request(t, "GET", "/api/v1/users", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"users":[]`)) || !bytes.Contains(data, []byte("per-user revocation")) {
		t.Fatalf("empty users %d %s", resp.StatusCode, data)
	}
	created, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": alicePassword})
	if created.StatusCode != 201 || strings.Contains(string(data), alicePassword) {
		t.Fatalf("create %d %s", created.StatusCode, data)
	}
	if !bytes.Contains(data, []byte(`"mieru","awg","vless"`)) {
		t.Fatalf("created protocols %s", data)
	}
	if env.gate.mieruUsers["alice"] != alicePassword || !env.gate.awgClients["alice"] || !env.gate.vless["alice"] {
		t.Fatal("missing gate user state")
	}
	resp, data = env.request(t, "GET", "/api/v1/users", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"name":"alice"`)) || !bytes.Contains(data, []byte(`"protocols":["mieru","awg","vless"]`)) {
		t.Fatalf("list %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": otherPassword})
	if resp.StatusCode != 409 {
		t.Fatalf("duplicate %d", resp.StatusCode)
	}
	resp, data = env.request(t, "POST", "/api/v1/users/alice/profiles/export", token, map[string]string{})
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"profiles"`)) || !bytes.Contains(data, []byte("moria.example")) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("export %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "POST", "/api/v1/users/alice/profiles/export", token, map[string]string{"password": wrongPassword})
	if resp.StatusCode != 409 || !bytes.Contains(data, []byte("profile export rejected")) {
		t.Fatalf("bad export %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "DELETE", "/api/v1/users/alice", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"deleted":["mieru","awg","vless"]`)) {
		t.Fatalf("delete %d %s", resp.StatusCode, data)
	}
	if env.gate.mieruUsers["alice"] != "" || env.gate.awgClients["alice"] || env.gate.vless["alice"] {
		t.Fatal("gate access not revoked")
	}
	resp, data = env.request(t, "DELETE", "/api/v1/users/alice", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"missing":["mieru","awg","vless"]`)) {
		t.Fatalf("idempotent delete %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "POST", "/api/v1/users/alice/profiles/export", token, map[string]string{})
	if resp.StatusCode != 409 {
		t.Fatalf("export after delete %d", resp.StatusCode)
	}
	info, err := os.Stat(env.cfg.StateFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions %v %v", info, err)
	}
}

func TestCreateUserRollbackAndGeneratedPassword(t *testing.T) {
	env := newTestEnv(t)
	token := env.login(t)
	env.gate.mu.Lock()
	env.gate.failAdd["awg"] = true
	env.gate.mu.Unlock()
	bobPassword := strings.Repeat("e", 16)
	resp, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "bob", "password": bobPassword})
	if resp.StatusCode != http.StatusBadGateway || !bytes.Contains(data, []byte(`"protocol":"awg"`)) || bytes.Contains(data, []byte(bobPassword)) {
		t.Fatalf("rollback response %d %s", resp.StatusCode, data)
	}
	env.gate.mu.Lock()
	if env.gate.mieruUsers["bob"] != "" || env.gate.awgClients["bob"] || env.gate.vless["bob"] {
		env.gate.mu.Unlock()
		t.Fatal("partial provisioning not rolled back")
	}
	env.gate.failAdd["awg"] = false
	env.gate.mu.Unlock()
	if _, ok := env.svc.state.Get("entry-a", "bob"); ok {
		t.Fatal("state stored for failed user")
	}
	resp, data = env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "carol"})
	if resp.StatusCode != 201 || strings.Contains(string(data), "password") {
		t.Fatalf("generated create %d %s", resp.StatusCode, data)
	}
	stored, ok := env.svc.state.Get("entry-a", "carol")
	if !ok || len(stored.Password) != 24 || env.gate.mieruUsers["carol"] != stored.Password {
		t.Fatalf("generated password state %+v %v", stored, ok)
	}
	resp, data = env.request(t, "POST", "/api/v1/users/carol/profiles/export", token, map[string]string{})
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(stored.Password)) {
		t.Fatalf("generated export %d %s", resp.StatusCode, data)
	}
}

func TestInvalidInputs(t *testing.T) {
	env := newTestEnv(t)
	resp, data := env.request(t, "GET", "/", "", nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"service":"avari-admin"`)) {
		t.Fatalf("root %d %s", resp.StatusCode, data)
	}
	token := env.login(t)
	for _, body := range []any{
		map[string]string{"name": "../bad"},
		map[string]string{"name": "okname", "password": "short"},
		map[string]any{"name": "okname", "extra": true},
	} {
		resp, _ = env.request(t, "POST", "/api/v1/users", token, body)
		if resp.StatusCode != 400 {
			t.Fatalf("body %v status %d", body, resp.StatusCode)
		}
	}
	resp, _ = env.request(t, "GET", "/api/v1/nodes/missing", token, nil)
	if resp.StatusCode != 404 {
		t.Fatalf("missing node %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "GET", "/api/v1/unknown", token, nil)
	if resp.StatusCode != 404 && resp.StatusCode != 405 {
		t.Fatalf("unknown path %d", resp.StatusCode)
	}
}

func TestServiceControlResetPasswordAndCascades(t *testing.T) {
	env := newTestEnv(t)
	token := env.login(t)
	resp, data := env.request(t, "POST", "/api/v1/nodes/entry-a/services/mieru", token, map[string]string{"action": "restart"})
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"success":true`)) {
		t.Fatalf("service control %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "POST", "/api/v1/nodes/entry-a/services/mieru", token, map[string]string{"action": "evil"})
	if resp.StatusCode != 400 {
		t.Fatalf("bad action %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "POST", "/api/v1/nodes/entry-a/services/bad", token, map[string]string{"action": "start"})
	if resp.StatusCode != 400 {
		t.Fatalf("bad protocol %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "POST", "/api/v1/nodes/missing/services/mieru", token, map[string]string{"action": "start"})
	if resp.StatusCode != 404 {
		t.Fatalf("missing node %d", resp.StatusCode)
	}
	alicePassword := strings.Repeat("f", 16)
	created, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": alicePassword})
	if created.StatusCode != 201 {
		t.Fatalf("create %d %s", created.StatusCode, data)
	}
	resp, data = env.request(t, "POST", "/api/v1/users/alice/password", token, map[string]string{})
	if resp.StatusCode != 200 || bytes.Contains(data, []byte("password")) {
		t.Fatalf("reset generated %d %s", resp.StatusCode, data)
	}
	stored, ok := env.svc.state.Get("entry-a", "alice")
	if !ok || stored.Password == alicePassword || len(stored.Password) != 24 || env.gate.mieruUsers["alice"] != stored.Password {
		t.Fatal("generated password reset not applied")
	}
	newPassword := strings.Repeat("g", 16)
	resp, _ = env.request(t, "POST", "/api/v1/users/alice/password", token, map[string]string{"password": newPassword})
	if resp.StatusCode != 200 || env.gate.mieruUsers["alice"] != newPassword {
		t.Fatalf("explicit reset %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "POST", "/api/v1/users/alice/password", token, map[string]string{"password": "short"})
	if resp.StatusCode != 400 {
		t.Fatalf("short reset %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "POST", "/api/v1/users/missing/password", token, map[string]string{"password": newPassword})
	if resp.StatusCode != 404 {
		t.Fatalf("missing reset %d", resp.StatusCode)
	}
	for _, tc := range []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{"PUT", "/api/v1/nodes/entry-a/cascades/mieru", `{"operation_id":"op1","version":2,"exits":[]}`, 200},
		{"POST", "/api/v1/nodes/entry-a/cascades/mieru/switch", `{"operation_id":"op2","version":2,"target_exit":"exit-a"}`, 200},
		{"POST", "/api/v1/nodes/entry-a/cascades/mieru/block", `{"operation_id":"op3","version":2}`, 200},
		{"POST", "/api/v1/nodes/entry-a/cascades/mieru/refresh", `{"operation_id":"op4","version":2}`, 200},
		{"PUT", "/api/v1/nodes/entry-a/cascades/bad", `{"operation_id":"op5","version":2}`, 400},
		{"PUT", "/api/v1/nodes/entry-a/cascades/mieru", `not-json`, 400},
		{"PUT", "/api/v1/nodes/missing/cascades/mieru", `{"operation_id":"op6","version":2}`, 404},
	} {
		req, err := http.NewRequest(tc.method, env.server.URL+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatalf("%s %s got %d want %d", tc.method, tc.path, res.StatusCode, tc.want)
		}
	}
}

func TestOperationsAudit(t *testing.T) {
	env := newTestEnv(t)
	token := env.login(t)
	alicePassword := strings.Repeat("h", 16)
	resp, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": alicePassword})
	if resp.StatusCode != 201 {
		t.Fatalf("create %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "DELETE", "/api/v1/users/alice", token, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("delete %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "GET", "/api/v1/operations?limit=10", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"path":"/api/v1/users/alice"`)) || !bytes.Contains(data, []byte(`"method":"DELETE"`)) || bytes.Contains(data, []byte(alicePassword)) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("operations %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "GET", "/api/v1/operations?limit=9999", token, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("invalid limit %d", resp.StatusCode)
	}
	info, err := os.Stat(defaultAuditPath(env.cfg.StateFile))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("audit permissions %v %v", info, err)
	}
}

func TestRollbackAfterTimeoutUsesFreshContext(t *testing.T) {
	env := newTestEnv(t)
	env.svc.timeout = 150 * time.Millisecond
	token := env.login(t)
	env.gate.mu.Lock()
	env.gate.hangAdd["awg"] = true
	env.gate.mu.Unlock()
	alicePassword := strings.Repeat("j", 16)
	resp, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": alicePassword})
	if resp.StatusCode != http.StatusBadGateway || !bytes.Contains(data, []byte(`"protocol":"awg"`)) {
		t.Fatalf("timeout rollback response %d %s", resp.StatusCode, data)
	}
	env.gate.mu.Lock()
	orphan := env.gate.mieruUsers["alice"]
	env.gate.mu.Unlock()
	if orphan != "" {
		t.Fatal("mieru user orphaned after AWG timeout")
	}
	if _, ok := env.svc.state.Get("entry-a", "alice"); ok {
		t.Fatal("state stored after failed provisioning")
	}
}

func TestResetPasswordStateFailureLeavesGateUnchanged(t *testing.T) {
	env := newTestEnv(t)
	token := env.login(t)
	original := strings.Repeat("k", 16)
	resp, data := env.request(t, "POST", "/api/v1/users", token, map[string]string{"name": "alice", "password": original})
	if resp.StatusCode != 201 {
		t.Fatalf("create %d %s", resp.StatusCode, data)
	}
	if err := os.Remove(env.cfg.StateFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(env.cfg.StateFile, 0700); err != nil {
		t.Fatal(err)
	}
	replacement := strings.Repeat("l", 16)
	resp, data = env.request(t, "POST", "/api/v1/users/alice/password", token, map[string]string{"password": replacement})
	if resp.StatusCode != 500 || !bytes.Contains(data, []byte("state could not be saved")) {
		t.Fatalf("state failure reset %d %s", resp.StatusCode, data)
	}
	env.gate.mu.Lock()
	got := env.gate.mieruUsers["alice"]
	env.gate.mu.Unlock()
	if got != original {
		t.Fatal("gate password changed despite state write failure")
	}
}

func TestDirectExitNodeUserManagement(t *testing.T) {
	env := newTestEnv(t)
	exitGate := newFakeGate(t)
	gate, err := NewGateClient(exitGate.server.URL, env.cfg.Nodes[1].TokenFile)
	if err != nil {
		t.Fatal(err)
	}
	env.svc.nodes["exit-b"].gate = gate
	token := env.login(t)
	resp, data := env.request(t, "GET", "/api/v1/users?node=exit-b", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"node_id":"exit-b"`)) {
		t.Fatalf("exit list %d %s", resp.StatusCode, data)
	}
	resp, _ = env.request(t, "GET", "/api/v1/users?node=missing", token, nil)
	if resp.StatusCode != 404 {
		t.Fatalf("missing node users %d", resp.StatusCode)
	}
	resp, _ = env.request(t, "GET", "/api/v1/users?node=exit-b&other=1", token, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("invalid query %d", resp.StatusCode)
	}
	alicePassword := strings.Repeat("m", 16)
	resp, data = env.request(t, "POST", "/api/v1/users?node=exit-b", token, map[string]string{"name": "alice", "password": alicePassword})
	if resp.StatusCode != 201 || !bytes.Contains(data, []byte(`"node_id":"exit-b"`)) {
		t.Fatalf("exit create %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "GET", "/api/v1/users", token, nil)
	if resp.StatusCode != 200 || bytes.Contains(data, []byte(`"name":"alice"`)) {
		t.Fatalf("entry list leaked exit user %d %s", resp.StatusCode, data)
	}
	resp, data = env.request(t, "POST", "/api/v1/users/alice/profiles/export?node=exit-b", token, map[string]string{})
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte("exit-b.example")) || !bytes.Contains(data, []byte(`"sni":"exit-b.example"`)) || !bytes.Contains(data, []byte(`"insecure":false`)) || !bytes.Contains(data, []byte("Endpoint = exit-b.example:51820")) {
		t.Fatalf("exit export %d %s", resp.StatusCode, data)
	}
	newPassword := strings.Repeat("n", 16)
	resp, data = env.request(t, "POST", "/api/v1/users/alice/password?node=exit-b", token, map[string]string{"password": newPassword})
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"node_id":"exit-b"`)) {
		t.Fatalf("exit reset %d %s", resp.StatusCode, data)
	}
	stored, ok := env.svc.state.Get("exit-b", "alice")
	if !ok || stored.Password != newPassword {
		t.Fatal("exit password state not stored separately")
	}
	if _, ok := env.svc.state.Get("entry-a", "alice"); ok {
		t.Fatal("exit state leaked to entry")
	}
	resp, data = env.request(t, "DELETE", "/api/v1/users/alice?node=exit-b", token, nil)
	if resp.StatusCode != 200 || !bytes.Contains(data, []byte(`"node_id":"exit-b"`)) || !bytes.Contains(data, []byte(`"deleted":["mieru","awg","vless"]`)) {
		t.Fatalf("exit delete %d %s", resp.StatusCode, data)
	}
}
