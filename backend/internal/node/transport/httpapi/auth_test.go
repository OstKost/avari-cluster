package httpapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/tma"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

const testOrigin = "https://admin.test"

type authFixture struct {
	t       *testing.T
	store   *accounts.Store
	mux     *http.ServeMux
	auth    *httpapi.AuthService
	storage *storage.Store
	now     time.Time
	root    ed25519.PrivateKey
	active  map[string]string
	fresh   bool
}

type fixtureRegistry struct {
	f *authFixture
}

func (r fixtureRegistry) GrantActive(_ context.Context, cluster, id, token string) (bool, error) {
	if cluster != "lab" || r.f.active[id] != token {
		return false, nil
	}
	return true, nil
}
func (r fixtureRegistry) CheckCritical(ctx context.Context, cluster, id, token string) error {
	if !r.f.fresh {
		return trust.ErrStale
	}
	ok, err := r.GrantActive(ctx, cluster, id, token)
	if err != nil || !ok {
		return trust.ErrUnauthorized
	}
	return nil
}

func (r fixtureRegistry) RequireFresh(context.Context) error {
	if !r.f.fresh {
		return trust.ErrStale
	}
	return nil
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	now := time.Unix(1_700_000_000, 0)
	store, err := accounts.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	hash, err := session.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), accounts.Account{ActorID: "admin-1", Login: "admin", PasswordHash: hash, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), accounts.Account{ActorID: "user-1", Login: "user", PasswordHash: hash, Role: "user", TelegramUserID: 42}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), accounts.Account{ActorID: "locked-1", Login: "locked", PasswordHash: hash, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	rootPub, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	f := &authFixture{t: t, store: store, now: now, root: rootPriv, active: map[string]string{}}
	mgr, err := session.NewManager(session.Config{ClusterID: "lab", NodeID: "node-a", IdleTTL: 30 * time.Minute, AbsoluteTTL: 8 * time.Hour, Store: session.NewMemoryStore(), Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	auth := &httpapi.AuthService{Accounts: store, Sessions: mgr, Origins: map[string]struct{}{testOrigin: {}}, IdleTTL: 30 * time.Minute, Now: func() time.Time { return f.now }}
	auth.AuthorizeAction = func(_ context.Context, role, action string) error {
		if !trust.RoleAllows(role, action) {
			return trust.ErrUnauthorized
		}
		if trust.IsCriticalGrantAction(action) && !f.fresh {
			return trust.ErrStale
		}
		return nil
	}
	opStore, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { opStore.Close() })
	auth.NodeID = "node-a"
	auth.ClusterID = "lab"
	auth.Store = opStore
	f.auth = auth
	f.storage = opStore
	v, err := trust.New("lab", rootPub, fixtureRegistry{f}, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	service, err := commands.New("node-b", opStore, v)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := httpapi.RegisterAuth(mux, auth); err != nil {
		t.Fatal(err)
	}
	if err := httpapi.RegisterSessionCommands(mux, service, auth); err != nil {
		t.Fatal(err)
	}
	f.mux = mux
	return f
}

func (f *authFixture) do(method, path, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	return w
}

func (f *authFixture) login(login, password string) (*httptest.ResponseRecorder, *http.Cookie, string) {
	f.t.Helper()
	w := f.do(http.MethodPost, "/api/v1/auth/password/login", `{"login":"`+login+`","password":"`+password+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	if w.Code != http.StatusOK {
		return w, nil, ""
	}
	var out struct {
		ActorID string `json:"actor_id"`
		Role    string `json:"role"`
		CSRF    string `json:"csrf_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == session.CookieName {
			cookie = c
		}
	}
	return w, cookie, out.CSRF
}

func TestPasswordLoginSessionCookieAndLogout(t *testing.T) {
	f := newAuthFixture(t)
	w, cookie, csrf := f.login("admin", "correct horse battery staple")
	if w.Code != http.StatusOK || cookie == nil || csrf == "" {
		t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Name != "__Host-avari_session" {
		t.Fatalf("cookie attributes: %+v", cookie)
	}
	if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "password") {
		t.Fatalf("unsafe login response: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "correct horse") {
		t.Fatal("password leaked")
	}
	// Wrong password is rejected without a session.
	if w, _, _ := f.login("admin", "wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	// Rate limiting after repeated failures.
	for i := 0; i < 5; i++ {
		f.do(http.MethodPost, "/api/v1/auth/password/login", `{"login":"locked","password":"wrong"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	}
	if w := f.do(http.MethodPost, "/api/v1/auth/password/login", `{"login":"locked","password":"correct horse battery staple"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}); w.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit not enforced: %d", w.Code)
	}
	// Logout requires session, trusted Origin and CSRF.
	if w := f.do(http.MethodPost, "/api/v1/auth/logout", "", map[string]string{"Origin": testOrigin}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("logout without csrf: %d", w.Code)
	}
	if w := f.do(http.MethodPost, "/api/v1/auth/logout", "", map[string]string{"Origin": "https://evil.test", "X-Avari-CSRF": csrf}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("logout untrusted origin: %d", w.Code)
	}
	w = f.do(http.MethodPost, "/api/v1/auth/logout", "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("logout failed: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodPost, "/api/v1/auth/logout", "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("session survived logout: %d", w.Code)
	}
}

func TestAuthorizeSessionRequestReturns401ForExpiredSessionAnd403ForCSRF(t *testing.T) {
	f := newAuthFixture(t)
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil || csrf == "" {
		t.Fatal("login failed")
	}
	sessionRequest := func(method, path, body string, headers map[string]string, withCookie bool) (*httptest.ResponseRecorder, bool) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if withCookie {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		ok := f.auth.AuthorizeSessionRequest(w, req)
		return w, ok
	}
	// Missing cookie -> contract 401 AuthError, never an empty 403.
	if w, ok := sessionRequest(http.MethodGet, "/api/v1/session", "", nil, false); ok || w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"code":"unauthenticated"`) {
		t.Fatalf("missing session: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
	// Valid session GET passes.
	if w, ok := sessionRequest(http.MethodGet, "/api/v1/session", "", nil, true); !ok || w.Code != http.StatusOK {
		t.Fatalf("valid session GET: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
	// Trusted mutation still requires Origin and CSRF, with 403 errors.
	if w, ok := sessionRequest(http.MethodPost, "/api/v1/session/commands", `{}`, map[string]string{"Content-Type": "application/json"}, true); ok || w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "untrusted origin") {
		t.Fatalf("missing origin: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
	if w, ok := sessionRequest(http.MethodPost, "/api/v1/session/commands", `{}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}, true); ok || w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid CSRF token") {
		t.Fatalf("missing csrf: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
	if w, ok := sessionRequest(http.MethodPost, "/api/v1/session/commands", `{}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, true); !ok || w.Code != http.StatusOK {
		t.Fatalf("valid mutation: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
	// Expired local session must surface as 401 for re-authentication.
	f.now = f.now.Add(31 * time.Minute)
	if w, ok := sessionRequest(http.MethodGet, "/api/v1/session", "", nil, true); ok || w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"code":"unauthenticated"`) {
		t.Fatalf("expired session: ok=%v code=%d body=%s", ok, w.Code, w.Body.String())
	}
}

func signTMA(t *testing.T, key ed25519.PrivateKey, botID int64, now time.Time, query string) string {
	t.Helper()
	return signTMAAs(t, key, botID, now, query, `{"id":42,"username":"alice"}`)
}

func signTMAAs(t *testing.T, key ed25519.PrivateKey, botID int64, now time.Time, query, user string) string {
	t.Helper()
	fields := map[string]string{"auth_date": strconv.FormatInt(now.Unix(), 10), "query_id": query, "user": user}
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	check := strconv.FormatInt(botID, 10) + ":WebAppData\n" + strings.Join(pairs, "\n")
	sig := ed25519.Sign(key, []byte(check))
	values := url.Values{}
	for k, v := range fields {
		values.Set(k, v)
	}
	values.Set("signature", base64.RawURLEncoding.EncodeToString(sig))
	values.Set("hash", "unauthenticated-without-bot-token")
	return values.Encode()
}

func TestTMALoginEd25519FallbackAndReplay(t *testing.T) {
	f := newAuthFixture(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	f.auth.TMA = &tma.Verifier{BotID: 123, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return f.now }}
	raw := signTMA(t, priv, 123, f.now, "q-1")
	w := f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"`+raw+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"user"`) {
		t.Fatalf("tma login: %d %s", w.Code, w.Body.String())
	}
	// Same query_id replay is rejected.
	if w := f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"`+raw+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}); w.Code != http.StatusForbidden {
		t.Fatalf("tma replay accepted: %d", w.Code)
	}
	// Invalid signature with fallback configured must not downgrade.
	bad := "auth_date=" + strconv.FormatInt(f.now.Unix(), 10) + "&user=%7B%22id%22%3A42%7D&signature=bad&query_id=q-bad"
	f.auth.Fallback = &tma.FallbackClient{URL: "http://127.0.0.1:1", PublicKey: pub, MaxAge: 5 * time.Minute}
	if w := f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"`+bad+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}); w.Code != http.StatusForbidden {
		t.Fatalf("invalid signature downgraded: %d", w.Code)
	}
	// Missing signature uses the dedicated fallback service.
	botToken := "synthetic-bot-token"
	fields := map[string]string{"auth_date": strconv.FormatInt(f.now.Unix(), 10), "query_id": "q-fallback", "user": `{"id":42,"username":"alice"}`}
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(botToken))
	h := hmac.New(sha256.New, secret.Sum(nil))
	h.Write([]byte(strings.Join(pairs, "\n")))
	values := url.Values{}
	for k, v := range fields {
		values.Set(k, v)
	}
	values.Set("hash", hex.EncodeToString(h.Sum(nil)))
	hmacRaw := values.Encode()
	fkeyPub, fkey, _ := ed25519.GenerateKey(rand.Reader)
	handler, err := tma.FallbackHandler(botToken, fkey, 5*time.Minute, 2*time.Minute, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	f.auth.Fallback = &tma.FallbackClient{URL: srv.URL, PublicKey: fkeyPub, MaxAge: 5 * time.Minute, Now: func() time.Time { return f.now }}
	if w := f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"`+hmacRaw+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}); w.Code != http.StatusOK {
		t.Fatalf("fallback login: %d %s", w.Code, w.Body.String())
	}
}

func TestTMALoginRoleUserAndAdminBindingIsolation(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	f.auth.TMA = &tma.Verifier{BotID: 123, PublicKey: pub, MaxAge: 5 * time.Minute, Now: func() time.Time { return f.now }}
	login := func(raw string) *httptest.ResponseRecorder {
		return f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"`+raw+`"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	}
	// One Telegram ID can be bound to only one account, even across roles.
	if err := f.store.BindTelegram(ctx, "admin-1", 42); !errors.Is(err, accounts.ErrConflict) {
		t.Fatalf("duplicate Telegram binding across roles: %v", err)
	}
	// An admin account may have its own Telegram ID, but TMA only admits role user.
	if err := f.store.BindTelegram(ctx, "admin-1", 77); err != nil {
		t.Fatal(err)
	}
	adminRaw := signTMAAs(t, priv, 123, f.now, "q-admin", `{"id":77,"username":"admin"}`)
	if w := login(adminRaw); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"admin"`) {
		t.Fatalf("TMA admin login failed: %d %s", w.Code, w.Body.String())
	}
	// A user with a bound Telegram ID logs in normally.
	if w := login(signTMA(t, priv, 123, f.now, "q-user-1")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"user"`) {
		t.Fatalf("user TMA login failed: %d %s", w.Code, w.Body.String())
	}
	// Promoting the same account to admin changes its only role and keeps TMA available.
	if _, err := f.store.SetRole(ctx, "user-1", "admin", 1); err != nil {
		t.Fatal(err)
	}
	if w := login(signTMA(t, priv, 123, f.now, "q-user-promoted")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"admin"`) {
		t.Fatalf("TMA rejected promoted admin account: %d %s", w.Code, w.Body.String())
	}
	// Demoting the same Telegram-bound account back to user restores TMA access.
	if _, err := f.store.SetRole(ctx, "user-1", "user", 2); err != nil {
		t.Fatal(err)
	}
	if w := login(signTMA(t, priv, 123, f.now, "q-user-demoted")); w.Code != http.StatusOK {
		t.Fatalf("TMA login after demotion failed: %d %s", w.Code, w.Body.String())
	}
}

func TestWebTelegramLogin(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()
	if err := f.store.BindTelegram(ctx, "admin-1", 77); err != nil {
		t.Fatal(err)
	}
	botToken := "synthetic-web-bot-token"
	fkeyPub, fkey, _ := ed25519.GenerateKey(rand.Reader)
	handler, err := tma.FallbackHandler(botToken, fkey, 5*time.Minute, 2*time.Minute, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	f.auth.Fallback = &tma.FallbackClient{URL: srv.URL, PublicKey: fkeyPub, MaxAge: 5 * time.Minute, Now: func() time.Time { return f.now }}
	sign := func(id int64, username string, authDate time.Time) map[string]string {
		fields := map[string]string{
			"id":         strconv.FormatInt(id, 10),
			"first_name": "Test",
			"username":   username,
			"auth_date":  strconv.FormatInt(authDate.Unix(), 10),
		}
		pairs := make([]string, 0, len(fields))
		for k, v := range fields {
			pairs = append(pairs, k+"="+v)
		}
		sort.Strings(pairs)
		secret := sha256.Sum256([]byte(botToken))
		mac := hmac.New(sha256.New, secret[:])
		mac.Write([]byte(strings.Join(pairs, "\n")))
		fields["hash"] = hex.EncodeToString(mac.Sum(nil))
		return fields
	}
	login := func(data map[string]string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"data": data})
		return f.do(http.MethodPost, "/api/v1/auth/telegram/web", string(raw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	}
	// User and admin accounts can both use Telegram web login; application checks the role.
	if w := login(sign(42, "alice", f.now)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"user"`) || len(w.Result().Cookies()) == 0 {
		t.Fatalf("user telegram web login: %d %s", w.Code, w.Body.String())
	}
	if w := login(sign(77, "admin", f.now)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"role":"admin"`) {
		t.Fatalf("admin telegram web login: %d %s", w.Code, w.Body.String())
	}
	if w := login(sign(99, "nobody", f.now)); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "account_not_bound") || len(w.Result().Cookies()) != 0 {
		t.Fatalf("unbound telegram login: %d %s", w.Code, w.Body.String())
	}
	tampered := sign(42, "alice", f.now)
	tampered["first_name"] = "Mallory"
	if w := login(tampered); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid_telegram_data") {
		t.Fatalf("tampered telegram login: %d %s", w.Code, w.Body.String())
	}
	expired := sign(42, "alice", f.now.Add(-10*time.Minute))
	if w := login(expired); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid_telegram_data") {
		t.Fatalf("expired telegram login: %d %s", w.Code, w.Body.String())
	}
	f.auth.Fallback = nil
	if w := login(sign(42, "alice", f.now)); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "telegram_login_unavailable") {
		t.Fatalf("unavailable telegram login: %d %s", w.Code, w.Body.String())
	}
}

func TestLinkTelegramSelf(t *testing.T) {
	f := newAuthFixture(t)
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	botToken := "synthetic-link-bot-token"
	fkeyPub, fkey, _ := ed25519.GenerateKey(rand.Reader)
	handler, err := tma.FallbackHandler(botToken, fkey, 5*time.Minute, 2*time.Minute, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	f.auth.Fallback = &tma.FallbackClient{URL: srv.URL, PublicKey: fkeyPub, MaxAge: 5 * time.Minute, Now: func() time.Time { return f.now }}
	sign := func(id int64, authDate time.Time) map[string]string {
		fields := map[string]string{
			"id":         strconv.FormatInt(id, 10),
			"first_name": "Test",
			"username":   "link-user",
			"auth_date":  strconv.FormatInt(authDate.Unix(), 10),
		}
		pairs := make([]string, 0, len(fields))
		for k, v := range fields {
			pairs = append(pairs, k+"="+v)
		}
		sort.Strings(pairs)
		secret := sha256.Sum256([]byte(botToken))
		mac := hmac.New(sha256.New, secret[:])
		mac.Write([]byte(strings.Join(pairs, "\n")))
		fields["hash"] = hex.EncodeToString(mac.Sum(nil))
		return fields
	}
	link := func(data map[string]string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"data": data})
		headers := map[string]string{"Content-Type": "application/json", "Origin": testOrigin}
		if csrf != "" {
			headers["X-Avari-CSRF"] = csrf
		}
		if cookie == nil {
			return f.do(http.MethodPost, "/api/v1/self/telegram/link", string(raw), headers)
		}
		return f.do(http.MethodPost, "/api/v1/self/telegram/link", string(raw), headers, cookie)
	}
	sessionFor := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		return f.do(http.MethodGet, "/api/v1/session", "", nil, cookie)
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	if w := sessionFor(adminCookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"telegram_bound":false`) {
		t.Fatalf("session before link: %d %s", w.Code, w.Body.String())
	}
	if w := link(sign(55, f.now), nil, adminCSRF); w.Code != http.StatusUnauthorized {
		t.Fatalf("link without session: %d %s", w.Code, w.Body.String())
	}
	if w := link(sign(55, f.now), adminCookie, ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid CSRF token") {
		t.Fatalf("link without CSRF: %d %s", w.Code, w.Body.String())
	}
	tampered := sign(55, f.now)
	tampered["first_name"] = "Mallory"
	if w := link(tampered, adminCookie, adminCSRF); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid_telegram_data") {
		t.Fatalf("tampered link: %d %s", w.Code, w.Body.String())
	}
	if w := link(sign(55, f.now.Add(-10*time.Minute)), adminCookie, adminCSRF); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid_telegram_data") {
		t.Fatalf("expired link: %d %s", w.Code, w.Body.String())
	}
	w := link(sign(55, f.now), adminCookie, adminCSRF)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"telegram_bound":true`) {
		t.Fatalf("link telegram: %d %s", w.Code, w.Body.String())
	}
	if w := sessionFor(adminCookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"telegram_bound":true`) {
		t.Fatalf("session after link: %d %s", w.Code, w.Body.String())
	}
	// Same Telegram ID to the same account is idempotent.
	if w := link(sign(55, f.now), adminCookie, adminCSRF); w.Code != http.StatusOK {
		t.Fatalf("idempotent link: %d %s", w.Code, w.Body.String())
	}
	// Another Telegram ID for the same account is rejected.
	if w := link(sign(56, f.now), adminCookie, adminCSRF); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "telegram_already_bound") {
		t.Fatalf("relink different telegram: %d %s", w.Code, w.Body.String())
	}
	// Same Telegram ID for another account is rejected across roles.
	_, otherCookie, otherCSRF := f.login("locked", "correct horse battery staple")
	if otherCookie == nil {
		t.Fatal("second admin login failed")
	}
	if w := link(sign(55, f.now), otherCookie, otherCSRF); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "telegram_already_linked") {
		t.Fatalf("duplicate telegram binding: %d %s", w.Code, w.Body.String())
	}
	// Without configured Telegram fallback the route fails explicitly.
	f.auth.Fallback = nil
	if w := link(sign(57, f.now), otherCookie, otherCSRF); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "telegram_login_unavailable") {
		t.Fatalf("unavailable link: %d %s", w.Code, w.Body.String())
	}
	// Audit records outcomes without Telegram data or hashes.
	events, err := f.store.Audit(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	sawAllowed := false
	for _, event := range events {
		if event.Action == "telegram_link" && event.Outcome == "Allowed" && event.ActorID == "admin-1" {
			sawAllowed = true
		}
	}
	if !sawAllowed {
		t.Fatalf("telegram link audit missing: %+v", events)
	}
}

func TestUpdateSelfAccountName(t *testing.T) {
	f := newAuthFixture(t)
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	_, cookie, csrf := f.login("user", "correct horse battery staple")
	if cookie == nil || csrf == "" {
		t.Fatal("user login failed")
	}
	if w := f.do(http.MethodGet, "/api/v1/session", "", nil, cookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":""`) {
		t.Fatalf("session before rename: %d %s", w.Code, w.Body.String())
	}
	patch := func(body string, headers map[string]string, withCookie bool) *httptest.ResponseRecorder {
		if withCookie {
			return f.do(http.MethodPatch, "/api/v1/self/account", body, headers, cookie)
		}
		return f.do(http.MethodPatch, "/api/v1/self/account", body, headers)
	}
	validHeaders := map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}
	if w := patch(`{"name":"Новое имя"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("rename without session: %d %s", w.Code, w.Body.String())
	}
	if w := patch(`{"name":"Новое имя"}`, map[string]string{"Content-Type": "application/json", "X-Avari-CSRF": csrf}, true); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "untrusted origin") {
		t.Fatalf("rename without origin: %d %s", w.Code, w.Body.String())
	}
	if w := patch(`{"name":"Новое имя"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin}, true); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid CSRF token") {
		t.Fatalf("rename without CSRF: %d %s", w.Code, w.Body.String())
	}
	if w := patch(`{"name":"Новое имя"}`, map[string]string{"Content-Type": "text/plain", "Origin": testOrigin, "X-Avari-CSRF": csrf}, true); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("rename wrong media type: %d %s", w.Code, w.Body.String())
	}
	for _, body := range []string{`{}`, `{"name":"x","actor_id":"admin-1"}`, `{"name":nope}`, `{"name":123}`} {
		if w := patch(body, validHeaders, true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid") {
			t.Fatalf("invalid body %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if w := patch(`{"name":"`+strings.Repeat("x", 129)+`"}`, validHeaders, true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_request") {
		t.Fatalf("long name: %d %s", w.Code, w.Body.String())
	}
	if w := patch(`{"name":"Bad\nName"}`, validHeaders, true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_request") {
		t.Fatalf("control char name: %d %s", w.Code, w.Body.String())
	}
	w := patch(`{"name":"  Новое имя  "}`, validHeaders, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"actor_id":"user-1"`) || !strings.Contains(w.Body.String(), `"name":"Новое имя"`) {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("rename cache header: %q", w.Header().Get("Cache-Control"))
	}
	if w := patch(`{"name":"Новое имя"}`, validHeaders, true); w.Code != http.StatusOK {
		t.Fatalf("idempotent rename: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(http.MethodGet, "/api/v1/session", "", nil, cookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"Новое имя"`) {
		t.Fatalf("session after rename: %d %s", w.Code, w.Body.String())
	}
	// The name change does not alter authentication identity or other accounts.
	if w := f.do(http.MethodGet, "/api/v1/session", "", nil, cookie); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"actor_id":"user-1"`) {
		t.Fatalf("actor changed: %d %s", w.Code, w.Body.String())
	}
	acc, err := f.store.FindByActor(context.Background(), "user-1")
	if err != nil || acc.DisplayName != "Новое имя" {
		t.Fatalf("stored display name: %+v %v", acc, err)
	}
	w = patch(`{"name":""}`, validHeaders, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":""`) {
		t.Fatalf("clear name: %d %s", w.Code, w.Body.String())
	}
	// Audit records outcomes without leaking the name value.
	events, err := f.store.Audit(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	sawAllowed := false
	for _, event := range events {
		if event.Action == "account_rename" && event.Outcome == "Allowed" && event.ActorID == "user-1" {
			sawAllowed = true
		}
		if strings.Contains(event.Detail, "Новое имя") {
			t.Fatalf("display name leaked into audit detail: %+v", event)
		}
	}
	if !sawAllowed {
		t.Fatalf("account rename audit missing: %+v", events)
	}
}

func TestSessionCommandsRolePolicyAndAudit(t *testing.T) {
	f := newAuthFixture(t)
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	payload := `{"protocol":"awg"}`
	sum := sha256.Sum256([]byte(payload))
	digest := hex.EncodeToString(sum[:])
	cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-1", ActorID: "admin-1", Role: "admin", Action: "create", OwnerID: "node-b", ProfileID: "p-1", ExpectedVersion: 0, PayloadSHA256: digest}
	body := func(cmd trust.SessionCommand, payload string) string {
		raw, _ := json.Marshal(map[string]any{"command": cmd, "payload": json.RawMessage(payload)})
		return string(raw)
	}
	w := f.do(http.MethodPost, "/api/v1/session/commands", body(cmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusAccepted || w.Header().Get("Location") != "/api/v1/operations/op-1" {
		t.Fatalf("session command: %d %s", w.Code, w.Body.String())
	}
	op, err := f.storage.Get(context.Background(), "op-1")
	if err != nil || op.Status != storage.AcceptedLocally || op.Command.Protocol != "awg" {
		t.Fatalf("operation: %+v %v", op, err)
	}
	// Wrong session actor is rejected and audited without secrets.
	bad := cmd
	bad.OperationID = "op-2"
	bad.ActorID = "admin-2"
	w = f.do(http.MethodPost, "/api/v1/session/commands", body(bad, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusForbidden {
		t.Fatalf("actor mismatch: %d", w.Code)
	}
	// A user session cannot execute an admin-only action.
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	userCmd := cmd
	userCmd.OperationID = "op-user-admin"
	userCmd.ActorID = "user-1"
	userCmd.Role = "user"
	w = f.do(http.MethodPost, "/api/v1/session/commands", body(userCmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"permission_denied"`) {
		t.Fatalf("user admin action: %d %s", w.Code, w.Body.String())
	}
	// Critical action requires fresh trust and is rejected when stale.
	critPayload := `{}`
	critSum := sha256.Sum256([]byte(critPayload))
	critCmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-4", ActorID: "admin-1", Role: "admin", Action: "critical:rotate", OwnerID: "node-b", ProfileID: "p-1", ExpectedVersion: 1, PayloadSHA256: hex.EncodeToString(critSum[:])}
	f.fresh = false
	w = f.do(http.MethodPost, "/api/v1/session/commands", body(critCmd, critPayload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale critical accepted: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Get(context.Background(), "op-4"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("stale critical changed state: %v", err)
	}
	f.fresh = true
	w = f.do(http.MethodPost, "/api/v1/session/commands", body(critCmd, critPayload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusAccepted {
		t.Fatalf("fresh critical rejected: %d %s", w.Code, w.Body.String())
	}
	// Auth audit contains no passwords, tokens or CSRF values.
	audit, err := f.store.Audit(context.Background(), 0, 100)
	if err != nil || len(audit) == 0 {
		t.Fatalf("audit: %v", err)
	}
	raw, _ := json.Marshal(audit)
	for _, secret := range []string{"correct horse", cookie.Value, csrf} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret leaked into audit: %s", secret)
		}
	}
}

func TestAuthOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatal(err)
	}
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	validate := func(req *http.Request, body string, w *httptest.ResponseRecorder, validateReq bool) {
		t.Helper()
		req.Body = io.NopCloser(strings.NewReader(body))
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatal(err)
		}
		input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
		if validateReq {
			if err := openapi3filter.ValidateRequest(ctx, input); err != nil {
				t.Fatalf("request contract: %v", err)
			}
		}
		output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: w.Code, Header: w.Header()}
		output.SetBodyBytes(w.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, output); err != nil {
			t.Fatalf("response contract: %v", err)
		}
	}
	f := newAuthFixture(t)
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	loginBody := `{"login":"admin","password":"correct horse battery staple"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password/login", strings.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	validate(req, loginBody, w, true)
	bad := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password/login", strings.NewReader(`{"login":"admin","password":"wrong"}`))
	bad.Header.Set("Content-Type", "application/json")
	bad.Header.Set("Origin", testOrigin)
	wb := httptest.NewRecorder()
	f.mux.ServeHTTP(wb, bad)
	if wb.Code != http.StatusUnauthorized {
		t.Fatalf("bad login: %d", wb.Code)
	}
	validate(bad, `{"login":"admin","password":"wrong"}`, wb, true)

	resetBody := `{"login":"user","password":"newpass1"}`
	resetReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password/reset", strings.NewReader(resetBody))
	resetReq.Header.Set("Content-Type", "application/json")
	resetReq.Header.Set("Origin", testOrigin)
	resetOut := httptest.NewRecorder()
	f.mux.ServeHTTP(resetOut, resetReq)
	if resetOut.Code != http.StatusAccepted {
		t.Fatalf("reset request: %d %s", resetOut.Code, resetOut.Body.String())
	}
	validate(resetReq, resetBody, resetOut, true)

	var loginOut struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginOut); err != nil || loginOut.CSRF == "" {
		t.Fatalf("login csrf: %v %s", err, w.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == session.CookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("login cookie missing")
	}
	renameBody := `{"name":"Администратор"}`
	renameReq := httptest.NewRequest(http.MethodPatch, "/api/v1/self/account", strings.NewReader(renameBody))
	renameReq.Header.Set("Content-Type", "application/json")
	renameReq.Header.Set("Origin", testOrigin)
	renameReq.Header.Set("X-Avari-CSRF", loginOut.CSRF)
	renameReq.AddCookie(sessionCookie)
	wr := httptest.NewRecorder()
	f.mux.ServeHTTP(wr, renameReq)
	if wr.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", wr.Code, wr.Body.String())
	}
	validate(renameReq, renameBody, wr, true)
	sessionReq := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
	sessionReq.AddCookie(sessionCookie)
	ws := httptest.NewRecorder()
	f.mux.ServeHTTP(ws, sessionReq)
	if ws.Code != http.StatusOK {
		t.Fatalf("session: %d %s", ws.Code, ws.Body.String())
	}
	validate(sessionReq, "", ws, true)
}

func TestClientRoutesSessionProfilesAndSelf(t *testing.T) {
	f := newAuthFixture(t)
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	_, adminCookie, adminCSRF := f.login("admin", "correct horse battery staple")
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}
	// Session info (no csrf token echo, grants list present).
	w := f.do(http.MethodGet, "/api/v1/session", "", map[string]string{}, adminCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"actor_id":"admin-1"`) || !strings.Contains(w.Body.String(), `"grants":[]`) {
		t.Fatalf("session info: %d %s", w.Code, w.Body.String())
	}
	// Session probe: no cookie -> 401; cookie -> 404.
	if w := f.do(http.MethodGet, "/api/v1/operations/session-probe", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("probe without session: %d", w.Code)
	}
	if w := f.do(http.MethodGet, "/api/v1/operations/session-probe", "", nil, adminCookie); w.Code != http.StatusNotFound {
		t.Fatalf("probe with session: %d", w.Code)
	}
	// Create profile with extended payload via session command.
	g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-create", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p-1", Action: "create", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
	token, _ := trust.SignGrantV3(f.root, g)
	f.active["g-create"] = token
	payload := `{"name":"Laptop","protocol":"awg","route":"Direct","owner_id":"node-b","user_id":"user-1","profile_id":"p-1"}`
	sum := sha256.Sum256([]byte(payload))
	cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-p1", ActorID: "admin-1", GrantID: "g-create", Action: "create", OwnerID: "node-b", ProfileID: "p-1", ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(sum[:])}
	raw, _ := json.Marshal(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)})
	w = f.do(http.MethodPost, "/api/v1/session/commands", string(raw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
	if w.Code != http.StatusAccepted {
		t.Fatalf("create extended: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Decide(context.Background(), "node-b", "op-p1"); err != nil {
		t.Fatalf("owner decide: %v", err)
	}
	w = f.do(http.MethodGet, "/api/v1/profiles", "", nil, adminCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"Laptop"`) || !strings.Contains(w.Body.String(), `"user_id":"user-1"`) || !strings.Contains(w.Body.String(), `"status":"Pending"`) {
		t.Fatalf("profiles list: %d %s", w.Code, w.Body.String())
	}
	// Rotate keeps profile metadata for admin list and self routes.
	rg := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-rotate-p1", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p-1", Action: "critical:rotate", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
	rtoken, _ := trust.SignGrantV3(f.root, rg)
	f.active["g-rotate-p1"] = rtoken
	rpayload := `{}`
	rsum := sha256.Sum256([]byte(rpayload))
	rcmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-p1-rotate", ActorID: "admin-1", GrantID: "g-rotate-p1", Action: "critical:rotate", OwnerID: "node-b", ProfileID: "p-1", ExpectedVersion: 1, PayloadSHA256: hex.EncodeToString(rsum[:])}
	rraw, _ := json.Marshal(map[string]any{"grant": rtoken, "command": rcmd, "payload": json.RawMessage(rpayload)})
	f.fresh = true
	w = f.do(http.MethodPost, "/api/v1/session/commands", string(rraw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": adminCSRF}, adminCookie)
	if w.Code != http.StatusAccepted {
		t.Fatalf("rotate extended: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Decide(context.Background(), "node-b", "op-p1-rotate"); err != nil {
		t.Fatalf("owner decide rotate: %v", err)
	}
	w = f.do(http.MethodGet, "/api/v1/profiles", "", nil, adminCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"Laptop"`) || !strings.Contains(w.Body.String(), `"user_id":"user-1"`) || !strings.Contains(w.Body.String(), `"route":"Direct"`) || !strings.Contains(w.Body.String(), `"version":2`) {
		t.Fatalf("profiles list after rotate: %d %s", w.Code, w.Body.String())
	}
	// Self create for user role.
	_, userCookie, userCSRF := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	ug := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-self", ActorID: "user-1", OwnerID: "node-b", ProfileID: "p-2", Action: "self:profile:create", Role: "user", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
	utoken, _ := trust.SignGrantV3(f.root, ug)
	f.active["g-self"] = utoken
	selfPayload := `{"name":"My phone","protocol":"hy2","route":"Direct","owner_id":"node-b","profile_id":"p-2"}`
	ssum := sha256.Sum256([]byte(selfPayload))
	scmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-p2", ActorID: "user-1", GrantID: "g-self", Action: "self:profile:create", OwnerID: "node-b", ProfileID: "p-2", ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(ssum[:])}
	sraw, _ := json.Marshal(map[string]any{"grant": utoken, "command": scmd, "payload": json.RawMessage(selfPayload)})
	w = f.do(http.MethodPost, "/api/v1/session/commands", string(sraw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": userCSRF}, userCookie)
	if w.Code != http.StatusAccepted {
		t.Fatalf("self create: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/self/profiles", "", nil, userCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"p-2"`) || !strings.Contains(w.Body.String(), `"status":"Pending"`) {
		t.Fatalf("self profiles before owner decision: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Decide(context.Background(), "node-b", "op-p2"); err != nil {
		t.Fatalf("owner decide self: %v", err)
	}
	w = f.do(http.MethodGet, "/api/v1/self/profiles", "", nil, userCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"p-2"`) || !strings.Contains(w.Body.String(), `"id":"p-1"`) {
		t.Fatalf("self profiles: %d %s", w.Code, w.Body.String())
	}
	// Audit read by session.
	w = f.do(http.MethodGet, "/api/v1/audit?operation_id=op-p1", "", nil, adminCookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"entries"`) {
		t.Fatalf("audit: %d %s", w.Code, w.Body.String())
	}
	// Missing hash/signature TMA initData returns 400 invalid request.
	w = f.do(http.MethodPost, "/api/v1/auth/tma", `{"init_data":"synthetic-invalid"}`, map[string]string{"Content-Type": "application/json", "Origin": testOrigin})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("malformed tma: %d %s", w.Code, w.Body.String())
	}
}

func TestSessionCreateRejectsDisabledVLESS(t *testing.T) {
	f := newAuthFixture(t)
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	payload := `{"name":"Old VLESS","protocol":"VLESS + REALITY","route":"Direct","owner_id":"node-b","profile_id":"p-vless"}`
	sum := sha256.Sum256([]byte(payload))
	g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-vless", ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p-vless", Action: "create", Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
	token, err := trust.SignGrantV3(f.root, g)
	if err != nil {
		t.Fatal(err)
	}
	f.active["g-vless"] = token
	cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: "op-vless", ActorID: "admin-1", GrantID: "g-vless", Action: "create", OwnerID: "node-b", ProfileID: "p-vless", ExpectedVersion: 0, PayloadSHA256: hex.EncodeToString(sum[:])}
	raw, _ := json.Marshal(map[string]any{"grant": token, "command": cmd, "payload": json.RawMessage(payload)})
	w := f.do(http.MethodPost, "/api/v1/session/commands", string(raw), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unsupported profile protocol") {
		t.Fatalf("disabled VLESS session create: %d %s", w.Code, w.Body.String())
	}
	if _, err := f.storage.Get(context.Background(), "op-vless"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("disabled VLESS session create changed state: %v", err)
	}
}

func TestTrustedOriginCORSAndPreflight(t *testing.T) {
	f := newAuthFixture(t)
	handler := f.auth.CORS(f.mux)
	do := func(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	preflight := do(http.MethodOptions, "/api/v1/session/commands", "", map[string]string{
		"Origin":                         testOrigin,
		"Access-Control-Request-Method":  http.MethodPost,
		"Access-Control-Request-Headers": "content-type, x-avari-csrf",
	})
	if preflight.Code != http.StatusNoContent {
		t.Fatalf("trusted preflight: %d %s", preflight.Code, preflight.Body.String())
	}
	if preflight.Header().Get("Access-Control-Allow-Origin") != testOrigin ||
		preflight.Header().Get("Access-Control-Allow-Credentials") != "true" ||
		!strings.Contains(preflight.Header().Get("Access-Control-Allow-Headers"), "X-Avari-CSRF") ||
		!strings.Contains(preflight.Header().Get("Access-Control-Allow-Methods"), "POST") ||
		!strings.Contains(preflight.Header().Get("Vary"), "Origin") {
		t.Fatalf("trusted preflight headers: %+v", preflight.Header())
	}
	untrusted := do(http.MethodOptions, "/api/v1/session/commands", "", map[string]string{
		"Origin":                        "https://evil.test",
		"Access-Control-Request-Method": http.MethodPost,
	})
	if untrusted.Code != http.StatusForbidden || untrusted.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("untrusted preflight: %d %+v", untrusted.Code, untrusted.Header())
	}
	login := do(http.MethodPost, "/api/v1/auth/password/login", `{"login":"admin","password":"correct horse battery staple"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       testOrigin,
	})
	if login.Code != http.StatusOK || login.Header().Get("Access-Control-Allow-Origin") != testOrigin || login.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("trusted login CORS: %d %+v", login.Code, login.Header())
	}
}

func TestSessionCommandsBlockUnblockProfile(t *testing.T) {
	f := newAuthFixture(t)
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-b", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	create := profiles.Command{OperationID: "op-create-b", ProfileID: "p-b", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Blocked candidate", Route: "Direct", UserID: "user-1", ServerID: "node-b"}
	if _, err := f.storage.Accept(context.Background(), create); err != nil {
		t.Fatal(err)
	}
	decision, err := f.storage.Decide(context.Background(), "node-b", create.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.storage.ConfirmRuntime(context.Background(), create.OperationID, *decision.Profile); err != nil {
		t.Fatal(err)
	}
	body := func(grant string, cmd trust.SessionCommand, payload string) string {
		raw, _ := json.Marshal(map[string]any{"grant": grant, "command": cmd, "payload": json.RawMessage(payload)})
		return string(raw)
	}
	send := func(action, opID string, version uint64, payload string, fresh bool) *httptest.ResponseRecorder {
		f.t.Helper()
		g := trust.GrantV3{Typ: trust.GrantV3Type, Cluster: "lab", GrantID: "g-" + action + "-" + opID, ActorID: "admin-1", OwnerID: "node-b", ProfileID: "p-b", Action: action, Role: "admin", NotBefore: f.now.Add(-time.Minute).Unix(), NotAfter: f.now.Add(time.Hour).Unix()}
		token, err := trust.SignGrantV3(f.root, g)
		if err != nil {
			t.Fatal(err)
		}
		f.active[g.GrantID] = token
		sum := sha256.Sum256([]byte(payload))
		cmd := trust.SessionCommand{V: "avari-session-command-v1", Cluster: "lab", OperationID: opID, ActorID: "admin-1", GrantID: g.GrantID, Action: action, OwnerID: "node-b", ProfileID: "p-b", ExpectedVersion: version, PayloadSHA256: hex.EncodeToString(sum[:])}
		f.fresh = fresh
		return f.do(http.MethodPost, "/api/v1/session/commands", body(token, cmd, payload), map[string]string{"Content-Type": "application/json", "Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	}
	// Stale trust rejects the critical block action without changing state.
	if w := send("block", "op-block-stale", 1, `{"access":"blocked"}`, false); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale block: %d %s", w.Code, w.Body.String())
	}
	if w := send("block", "op-block", 1, `{"access":"blocked"}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("block: %d %s", w.Code, w.Body.String())
	}
	decision, err = f.storage.Decide(context.Background(), "node-b", "op-block")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.storage.ConfirmRuntime(context.Background(), "op-block", *decision.Profile); err != nil {
		t.Fatal(err)
	}
	w := f.do(http.MethodGet, "/api/v1/profiles", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"p-b"`) || !strings.Contains(w.Body.String(), `"status":"Blocked"`) || !strings.Contains(w.Body.String(), `"version":2`) {
		t.Fatalf("blocked profile view: %d %s", w.Code, w.Body.String())
	}
	if w := send("unblock", "op-unblock", 2, `{"access":"active"}`, true); w.Code != http.StatusAccepted {
		t.Fatalf("unblock: %d %s", w.Code, w.Body.String())
	}
	decision, err = f.storage.Decide(context.Background(), "node-b", "op-unblock")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.storage.ConfirmRuntime(context.Background(), "op-unblock", *decision.Profile); err != nil {
		t.Fatal(err)
	}
	w = f.do(http.MethodGet, "/api/v1/profiles", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"Applied"`) || !strings.Contains(w.Body.String(), `"version":3`) {
		t.Fatalf("unblocked profile view: %d %s", w.Code, w.Body.String())
	}
	// Invalid access payload is rejected before admission.
	if w := send("block", "op-bad-payload", 3, `{"access":"active"}`, true); w.Code != http.StatusBadRequest {
		t.Fatalf("bad block payload: %d %s", w.Code, w.Body.String())
	}
}

type fakeClientRegistry struct {
	active map[string]bool
	grants []trust.GrantV3Record
	nodes  []trust.NodeRecord
}

func (r *fakeClientRegistry) ListGrantV3(_ context.Context, actorID, role string) ([]trust.GrantV3Record, error) {
	var out []trust.GrantV3Record
	for _, grant := range r.grants {
		if actorID != "" && grant.GrantID != actorID && grant.Role != role {
			continue
		}
		out = append(out, grant)
	}
	return out, nil
}

func (r *fakeClientRegistry) ListNodes(context.Context) ([]trust.NodeRecord, error) {
	return r.nodes, nil
}

func (r *fakeClientRegistry) HasActiveGrant(_ context.Context, actorID, action string, _ time.Time) (bool, error) {
	return r.active[actorID+"|"+action], nil
}

func TestClientReadSlicesUseRolePolicyAndReturnShapes(t *testing.T) {
	f := newAuthFixture(t)
	registry := &fakeClientRegistry{
		active: map[string]bool{},
		grants: []trust.GrantV3Record{
			{GrantID: "g-1", Action: "membership:read", Role: "admin"},
			{GrantID: "g-2", Action: "trust:read", Role: "admin"},
		},
		nodes: []trust.NodeRecord{{NodeID: "node-a", Subject: "node-a", Role: "node", Status: "Active", KeyFingerprint: "SHA256:abc"}},
	}
	if err := httpapi.RegisterClientRoutes(f.mux, &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, Registry: registry, NodeID: "node-a", ClusterID: "lab", Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	_, cookie, _ := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	_, userCookie, _ := f.login("user", "correct horse battery staple")
	if userCookie == nil {
		t.Fatal("user login failed")
	}
	// Admin reads are allowed by role; user sessions get a clear permission_denied.
	if w := f.do(http.MethodGet, "/api/v1/membership", "", nil, userCookie); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"permission_denied"`) {
		t.Fatalf("user membership read: %d %s", w.Code, w.Body.String())
	}
	w := f.do(http.MethodGet, "/api/v1/membership", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"key_fingerprint":"SHA256:abc"`) || !strings.Contains(w.Body.String(), `"node_id":"node-a"`) {
		t.Fatalf("membership read: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/trust", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"checkpoint_version":0`) || !strings.Contains(w.Body.String(), `"authority":"lab"`) {
		t.Fatalf("trust read: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/grants", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"g-1"`) || !strings.Contains(w.Body.String(), `"g-2"`) {
		t.Fatalf("grants read: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/nodes", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"node-a"`) || !strings.Contains(w.Body.String(), `"role":"Owner"`) {
		t.Fatalf("nodes read: %d %s", w.Code, w.Body.String())
	}
	w = f.do(http.MethodGet, "/api/v1/roles", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"admin"`) || !strings.Contains(w.Body.String(), `"id":"user"`) {
		t.Fatalf("roles read: %d %s", w.Code, w.Body.String())
	}
	// Session exposes role permissions.
	w = f.do(http.MethodGet, "/api/v1/session", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"permissions":[`) || !strings.Contains(w.Body.String(), `"profile:read"`) {
		t.Fatalf("session permissions: %d %s", w.Code, w.Body.String())
	}
}

func TestMonitoringOverviewProxiesCollector(t *testing.T) {
	f := newAuthFixture(t)
	const token = "collector-api-token"
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/monitoring/status":
			now := f.now.UTC().Format(time.RFC3339)
			_, _ = w.Write([]byte(`{"probes":[{"probe_id":"probe-local-1","node_id":"node-a","point":"local","status":"Up","freshness":"Fresh","last_seen":"` + now + `","last_observed":"` + now + `","checks":[{"point":"local","type":"Connectivity","target":"http://127.0.0.1:8091/healthz","status":"Up","freshness":"Fresh","observed_at":"` + now + `"}]}]}`))
		case "/api/v1/monitoring/connectivity":
			_, _ = w.Write([]byte(`{"cells":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer collector.Close()
	api := &httpapi.ClientAPI{Auth: f.auth, Store: f.storage, NodeID: "node-a", ClusterID: "lab", CollectorURL: collector.URL, CollectorToken: token, Now: func() time.Time { return f.now }}
	if err := httpapi.RegisterClientRoutes(f.mux, api); err != nil {
		t.Fatal(err)
	}
	_, cookie, _ := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	w := f.do(http.MethodGet, "/api/v1/monitoring/overview", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"collector_available":true`) || !strings.Contains(w.Body.String(), `"probe-local-1"`) || !strings.Contains(w.Body.String(), `"healthy"`) {
		t.Fatalf("monitoring overview: %d %s", w.Code, w.Body.String())
	}
	collector.Close()
	w = f.do(http.MethodGet, "/api/v1/monitoring/overview", "", nil, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"collector_available":false`) || strings.Contains(w.Body.String(), token) {
		t.Fatalf("monitoring overview collector down: %d %s", w.Code, w.Body.String())
	}
}

func TestTelegramBotLogin(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()
	if err := f.store.BindTelegram(ctx, "admin-1", 77); err != nil {
		t.Fatal(err)
	}
	botLoginMux := http.NewServeMux()
	if err := httpapi.RegisterOperatorTelegramLogin(botLoginMux, f.auth, func(*http.Request) bool { return true }); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Content-Type": "application/json", "Origin": testOrigin}
	startLogin := func() (string, string) {
		w := f.do(http.MethodPost, "/api/v1/auth/telegram/bot/start", `{}`, headers)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("start bot login: %d %s", w.Code, w.Body.String())
		}
		var out struct {
			Token     string `json:"token"`
			PollToken string `json:"poll_token"`
			ExpiresAt string `json:"expires_at"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" || out.PollToken == "" || out.ExpiresAt == "" || out.Token == out.PollToken {
			t.Fatalf("start response: %s", w.Body.String())
		}
		return out.Token, out.PollToken
	}
	exchange := func(token, pollToken string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]string{"token": token, "poll_token": pollToken})
		return f.do(http.MethodPost, "/api/v1/auth/telegram/bot/exchange", string(raw), headers)
	}
	claim := func(token string, telegramID int64) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"token": token, "telegram_user_id": telegramID})
		req := httptest.NewRequest(http.MethodPost, "/admin/v1/telegram/login/claim", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		botLoginMux.ServeHTTP(rec, req)
		return rec
	}

	// Untrusted Origin is rejected before issuing a login request.
	if w := f.do(http.MethodPost, "/api/v1/auth/telegram/bot/start", `{}`, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.test"}); w.Code != http.StatusForbidden {
		t.Fatalf("untrusted start origin: %d %s", w.Code, w.Body.String())
	}

	token, pollToken := startLogin()
	// Before bot confirmation polling returns 202 pending without a cookie.
	w := exchange(token, pollToken)
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"status":"pending"`) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("pending exchange: %d %s", w.Code, w.Body.String())
	}
	// Wrong poll token does not reveal or consume the request.
	if w := exchange(token, "wrong-poll-token"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "telegram_login_invalid") {
		t.Fatalf("wrong poll token: %d %s", w.Code, w.Body.String())
	}
	// An unbound Telegram account is rejected and consumes the request.
	unboundToken, unboundPoll := startLogin()
	if rec := claim(unboundToken, 999); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "account_not_bound") {
		t.Fatalf("unbound claim: %d %s", rec.Code, rec.Body.String())
	}
	if w := exchange(unboundToken, unboundPoll); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "telegram_login_invalid") {
		t.Fatalf("unbound request exchange: %d %s", w.Code, w.Body.String())
	}
	// Bot confirmation approves exactly one session exchange.
	if rec := claim(token, 77); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"approved":true`) || !strings.Contains(rec.Body.String(), `"actor_id":"admin-1"`) || strings.Contains(rec.Body.String(), token) {
		t.Fatalf("claim login: %d %s", rec.Code, rec.Body.String())
	}
	if rec := claim(token, 77); rec.Code != http.StatusNotFound {
		t.Fatalf("repeated claim: %d %s", rec.Code, rec.Body.String())
	}
	w = exchange(token, pollToken)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"actor_id":"admin-1"`) || !strings.Contains(w.Body.String(), `"role":"admin"`) || len(w.Result().Cookies()) == 0 {
		t.Fatalf("approved exchange: %d %s", w.Code, w.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == session.CookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.Secure || !sessionCookie.HttpOnly {
		t.Fatalf("session cookie: %+v", sessionCookie)
	}
	if w := exchange(token, pollToken); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "telegram_login_invalid") {
		t.Fatalf("reused exchange: %d %s", w.Code, w.Body.String())
	}
	// Expired requests answer 410 at exchange and claim.
	expiredToken, expiredPoll := startLogin()
	expiredClaim, _ := startLogin()
	f.now = f.now.Add(accounts.TelegramLoginTokenTTL + time.Minute)
	if w := exchange(expiredToken, expiredPoll); w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "telegram_login_expired") {
		t.Fatalf("expired exchange: %d %s", w.Code, w.Body.String())
	}
	if rec := claim(expiredClaim, 77); rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "login_token_expired") {
		t.Fatalf("expired claim: %d %s", rec.Code, rec.Body.String())
	}

	// Audit contains outcomes and actor without raw deep-link/poll secrets.
	events, err := f.store.Audit(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	rawAudit, _ := json.Marshal(events)
	for _, event := range events {
		if event.Action == "telegram_bot_login" && event.Outcome == "Allowed" && event.ActorID == "admin-1" {
			// found
			goto auditChecked
		}
	}
	t.Fatalf("telegram bot login audit missing: %s", rawAudit)
auditChecked:
	for _, secret := range []string{token, pollToken, expiredToken, expiredPoll} {
		if strings.Contains(string(rawAudit), secret) {
			t.Fatalf("telegram bot login secret leaked into audit: %s", secret)
		}
	}
}

func TestTelegramLinkTokenDeepLink(t *testing.T) {
	f := newAuthFixture(t)
	_, cookie, csrf := f.login("admin", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("admin login failed")
	}
	headers := map[string]string{"Origin": testOrigin, "X-Avari-CSRF": csrf}
	if w := f.do(http.MethodPost, "/api/v1/self/telegram/link-token", "", headers, cookie); w.Code != http.StatusOK {
		t.Fatalf("issue token: %d %s", w.Code, w.Body.String())
	}
	// Re-request to capture a real token for the claim flow.
	w := f.do(http.MethodPost, "/api/v1/self/telegram/link-token", "", headers, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("issue token: %d %s", w.Code, w.Body.String())
	}
	var issued struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil || issued.Token == "" || issued.ExpiresAt == "" {
		t.Fatalf("token response: %s", w.Body.String())
	}
	if w := f.do(http.MethodPost, "/api/v1/self/telegram/link-token", "", map[string]string{"Origin": testOrigin}, cookie); w.Code != http.StatusForbidden {
		t.Fatalf("token without CSRF: %d %s", w.Code, w.Body.String())
	}
	mux := http.NewServeMux()
	if err := httpapi.RegisterOperatorTelegramLink(mux, f.auth, func(*http.Request) bool { return true }); err != nil {
		t.Fatal(err)
	}
	claim := func(token string, telegramID int64) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"token": token, "telegram_user_id": telegramID})
		req := httptest.NewRequest(http.MethodPost, "/admin/v1/telegram/link/claim", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := claim(issued.Token, 77); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"telegram_bound":true`) {
		t.Fatalf("claim link token: %d %s", rec.Code, rec.Body.String())
	}
	// The token is single-use.
	if rec := claim(issued.Token, 77); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "link_token_invalid") {
		t.Fatalf("reuse link token: %d %s", rec.Code, rec.Body.String())
	}
	// A token for an already-bound account with a different Telegram ID is consumed and rejected.
	token2, _, err := f.store.IssueTelegramLinkToken(context.Background(), "admin-1", f.now)
	if err != nil {
		t.Fatal(err)
	}
	if rec := claim(token2, 78); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "telegram_already_bound") {
		t.Fatalf("conflicting claim: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := f.store.FindByTelegramID(context.Background(), 77); err != nil {
		t.Fatalf("telegram binding missing after claim: %v", err)
	}
	acc, err := f.store.FindByActor(context.Background(), "admin-1")
	if err != nil || acc.TelegramUserID != 77 {
		t.Fatalf("unexpected account after claim: %+v %v", acc, err)
	}
	// Expired token returns 410 Gone.
	token3, _, err := f.store.IssueTelegramLinkToken(context.Background(), "locked-1", f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(accounts.TelegramLinkTokenTTL + time.Minute)
	if rec := claim(token3, 79); rec.Code != http.StatusGone || !strings.Contains(rec.Body.String(), "link_token_expired") {
		t.Fatalf("expired claim: %d %s", rec.Code, rec.Body.String())
	}
}
