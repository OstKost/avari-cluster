package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func createMCPTokenRequest(t *testing.T, f *authFixture, cookie *http.Cookie, csrf, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	h := map[string]string{"Content-Type": "application/json"}
	for k, v := range headers {
		h[k] = v
	}
	if _, ok := h["Origin"]; !ok {
		h["Origin"] = testOrigin
	}
	if _, ok := h["X-Avari-CSRF"]; !ok && csrf != "" {
		h["X-Avari-CSRF"] = csrf
	}
	return f.do(http.MethodPost, "/api/v1/self/mcp/tokens", body, h, cookie)
}

func TestMCPTokenRoutesRequireSessionOriginCSRF(t *testing.T) {
	f := newAuthFixture(t)
	// No session.
	if w := f.do(http.MethodGet, "/api/v1/self/mcp/tokens", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("list without session: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodPost, "/api/v1/self/mcp/tokens", `{"name":"agent","scopes":["profiles:read"]}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}); w.Code != http.StatusUnauthorized {
		t.Fatalf("create without session: %d %s", w.Code, w.Body.String())
	}
	_, cookie, csrf := f.login("user", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	// Missing Origin and missing CSRF are rejected.
	if w := f.do(http.MethodPost, "/api/v1/self/mcp/tokens", `{"name":"agent","scopes":["profiles:read"]}`, map[string]string{"Content-Type": "application/json", "X-Avari-CSRF": csrf}, cookie); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "untrusted origin") {
		t.Fatalf("create without origin: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodPost, "/api/v1/self/mcp/tokens", `{"name":"agent","scopes":["profiles:read"]}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}, cookie); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid CSRF") {
		t.Fatalf("create without csrf: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/unknown", "", map[string]string{"Origin": "https://evil.test", "X-Avari-CSRF": csrf}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("delete untrusted origin: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/unknown", "", map[string]string{"Origin": testOrigin}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("delete without csrf: %d %s", w.Code, w.Body.String())
	}
	// GET list works with cookie only (no CSRF/Origin).
	if w := f.do(http.MethodGet, "/api/v1/self/mcp/tokens", "", nil, cookie); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list with session: %d %s", w.Code, w.Body.String())
	}
}

func TestMCPTokenRoutesTelegramRequiredAndScopeRules(t *testing.T) {
	f := newAuthFixture(t)
	// locked-1 is an active admin without Telegram binding.
	_, lockedCookie, lockedCSRF := f.login("locked", "correct horse battery staple")
	if lockedCookie == nil {
		t.Fatal("locked login failed")
	}
	if w := createMCPTokenRequest(t, f, lockedCookie, lockedCSRF, `{"name":"servers","scopes":["servers:read"]}`, nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"telegram_required"`) {
		t.Fatalf("unbound create: %d %s", w.Code, w.Body.String())
	}

	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	// User cannot request admin scopes, unknown scopes or duplicates.
	for _, body := range []string{
		`{"name":"bad","scopes":["servers:read"]}`,
		`{"name":"bad","scopes":["requests:read"]}`,
		`{"name":"bad","scopes":["profiles:read","profiles:read"]}`,
		`{"name":"bad","scopes":["nope"]}`,
		`{"name":"bad","scopes":[]}`,
		`{"name":"","scopes":["profiles:read"]}`,
		`{"name":"bad","scopes":["profiles:read"],"extra":true}`,
	} {
		if w := createMCPTokenRequest(t, f, userCookie, userCSRF, body, nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"invalid_request"`) {
			t.Fatalf("user invalid body %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	// User valid scopes subset accepted.
	w := createMCPTokenRequest(t, f, userCookie, userCSRF, `{"name":"agent","scopes":["profiles:write","profiles:read"]}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("user create: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
	var created struct {
		ID        string   `json:"id"`
		Token     string   `json:"token"`
		Name      string   `json:"name"`
		Scopes    []string `json:"scopes"`
		ExpiresAt string   `json:"expires_at"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || len(created.Token) != 43 || created.Name != "agent" || len(created.Scopes) != 2 ||
		created.Scopes[0] != "profiles:read" || created.Scopes[1] != "profiles:write" {
		t.Fatalf("created: %+v", created)
	}
	if _, err := time.Parse(time.RFC3339, created.ExpiresAt); err != nil {
		t.Fatalf("expires_at: %v", err)
	}

	// Admin must be Telegram-bound to manage tokens and may only request
	// admin scopes; user scopes are rejected.
	if err := f.store.BindTelegram(context.Background(), "admin-1", 777); err != nil {
		t.Fatal(err)
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	for _, body := range []string{
		`{"name":"bad","scopes":["profiles:read"]}`,
		`{"name":"bad","scopes":["profiles:write"]}`,
		`{"name":"bad","scopes":[]}`,
	} {
		if w := createMCPTokenRequest(t, f, adminCookie, adminCSRF, body, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("admin invalid body %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	w = createMCPTokenRequest(t, f, adminCookie, adminCSRF, `{"name":"ops","scopes":["servers:read","requests:read"]}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("admin create: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "correct horse") {
		t.Fatal("secret leaked")
	}
}

func TestMCPTokenListRevokeAndForeignIsolation(t *testing.T) {
	f := newAuthFixture(t)
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	createdResp := createMCPTokenRequest(t, f, userCookie, userCSRF, `{"name":"agent","scopes":["profiles:read"]}`, nil)
	if createdResp.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", createdResp.Code, createdResp.Body.String())
	}
	var created struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(createdResp.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// GET lists metadata and never exposes the raw value.
	listResp := f.do(http.MethodGet, "/api/v1/self/mcp/tokens", "", nil, userCookie)
	if listResp.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listResp.Code, listResp.Body.String())
	}
	if strings.Contains(listResp.Body.String(), created.Token) || strings.Contains(listResp.Body.String(), "token_hash") {
		t.Fatalf("raw token/hash leaked in list: %s", listResp.Body.String())
	}
	var list struct {
		Tokens []map[string]any `json:"tokens"`
	}
	if err := json.Unmarshal(listResp.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tokens) != 1 || list.Tokens[0]["id"] != created.ID || list.Tokens[0]["active"] != true {
		t.Fatalf("list body: %+v", list)
	}
	if _, ok := list.Tokens[0]["token"]; ok {
		t.Fatal("token field exposed in list")
	}

	// A bound admin cannot revoke another actor's token (404, no state change).
	if err := f.store.BindTelegram(context.Background(), "admin-1", 777); err != nil {
		t.Fatal(err)
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/"+created.ID, "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie); w.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke: %d %s", w.Code, w.Body.String())
	}
	if _, _, err := f.store.AuthenticateMCPToken(context.Background(), created.Token, f.now); err != nil {
		t.Fatalf("token should remain valid after foreign revoke: %v", err)
	}

	// Owner revokes: 204, token stops authenticating immediately, repeat is 204.
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/"+created.ID, "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	if _, _, err := f.store.AuthenticateMCPToken(context.Background(), created.Token, f.now); err == nil {
		t.Fatal("revoked token still authenticates")
	}
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/"+created.ID, "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie); w.Code != http.StatusNoContent {
		t.Fatalf("repeat revoke: %d %s", w.Code, w.Body.String())
	}
	listResp = f.do(http.MethodGet, "/api/v1/self/mcp/tokens", "", nil, userCookie)
	if !strings.Contains(listResp.Body.String(), `"active":false`) || !strings.Contains(listResp.Body.String(), `"revoked_at"`) {
		t.Fatalf("revoked list: %s", listResp.Body.String())
	}
	if strings.Contains(listResp.Body.String(), created.Token) {
		t.Fatal("raw token leaked after revoke")
	}
	if w := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/does-not-exist", "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie); w.Code != http.StatusNotFound {
		t.Fatalf("unknown revoke: %d", w.Code)
	}
}
