package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/passkey"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/tma"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// AuthService wires Admin/Web ЛК/TMA authentication endpoints. It never
// logs passwords, session tokens, CSRF tokens or Telegram initData.
type AuthService struct {
	Accounts    *accounts.Store
	Sessions    *session.Manager
	TMA         *tma.Verifier
	Fallback    *tma.FallbackClient
	Passkeys    *passkey.Manager
	Origins     map[string]struct{}
	IdleTTL     time.Duration
	AbsoluteTTL time.Duration
	Now         func() time.Time
	limiter     *loginLimiter
	limiterMu   sync.Mutex
	billingMu   sync.Mutex
	billingHits map[string]billingAttempt
	// BillingRateLimit/BillingRateWindow tune the payment submission limiter.
	BillingRateLimit  int
	BillingRateWindow time.Duration
	// MCPTokenTTL is the lifetime of newly issued MCP bearer tokens. Zero uses
	// the default 90 days.
	MCPTokenTTL time.Duration
	// Optional composition used by session commands and client read routes.
	Store     *storage.Store
	Catalog   *catalog.Catalog
	Registry  *trust.SignedRegistry
	Freshness *trust.Freshness
	NodeID    string
	ClusterID string
	// AuthorizeAction is the composition hook for role + fresh-trust
	// authorization of session commands. When nil, the role policy is applied
	// and critical actions require a configured Freshness gate.
	AuthorizeAction func(context.Context, string, string) error
	// Submitter executes verified session commands for MCP confirmation flows
	// using the same command service as /api/v1/session/commands.
	Submitter Submitter
	// Admin domain store and profile reader used by session mutations and
	// profile-limit enforcement. Production composition always sets both.
	Admin    *admin.Store
	Profiles interface {
		ListProfileViewsForUser(context.Context, string) ([]storage.ProfileView, error)
	}
}

type authErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Action  string `json:"action,omitempty"`
	} `json:"error"`
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	writeAuthErrorAction(w, status, code, message, "")
}

func writeAuthErrorAction(w http.ResponseWriter, status int, code, message, action string) {
	var body authErrorBody
	body.Error.Code = code
	body.Error.Message = message
	body.Error.Action = action
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (a *AuthService) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *AuthService) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	if len(a.Origins) == 0 {
		return false
	}
	_, ok := a.Origins[origin]
	return ok
}

func (a *AuthService) checkOriginIfPresent(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if _, ok := a.Origins[origin]; !ok || len(a.Origins) == 0 {
		writeAuthError(w, http.StatusForbidden, "forbidden", "untrusted origin")
		return false
	}
	return true
}

func (a *AuthService) checkMutationOrigin(w http.ResponseWriter, r *http.Request) bool {
	if !a.originAllowed(r) {
		writeAuthError(w, http.StatusForbidden, "forbidden", "untrusted origin")
		return false
	}
	return true
}

// authorizeAction applies the single role policy to a session action. Critical
// actions additionally require a fresh trust checkpoint.
func (a *AuthService) authorizeAction(ctx context.Context, role, action string) error {
	if a.AuthorizeAction != nil {
		return a.AuthorizeAction(ctx, role, action)
	}
	if !trust.RoleAllows(role, action) {
		return trust.ErrUnauthorized
	}
	if trust.IsCriticalGrantAction(action) {
		if a.Freshness == nil {
			return trust.ErrStale
		}
		return a.Freshness.RequireFresh(ctx)
	}
	return nil
}

// RequestSession exposes cookie authentication to handlers that need the
// session principal without writing an HTTP error.
func (a *AuthService) RequestSession(r *http.Request) (session.Session, error) {
	s, _, err := a.sessionFromRequest(r)
	return s, err
}

func (a *AuthService) sessionFromRequest(r *http.Request) (session.Session, string, error) {
	cookies := r.CookiesNamed(session.CookieName)
	if len(cookies) != 1 || cookies[0].Value == "" {
		return session.Session{}, "", session.ErrInvalidToken
	}
	raw := cookies[0].Value
	s, err := a.Sessions.Authenticate(r.Context(), raw)
	if err != nil {
		return session.Session{}, "", err
	}
	return s, raw, nil
}

// AuthorizeSession authenticates a session cookie and, for state-changing
// requests, requires trusted Origin and the CSRF header bound to the session.
func (a *AuthService) AuthorizeSession(w http.ResponseWriter, r *http.Request, requireCSRF bool) (session.Session, string, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if !a.checkMutationOrigin(w, r) {
			return session.Session{}, "", false
		}
	}
	s, raw, err := a.sessionFromRequest(r)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return session.Session{}, "", false
	}
	if requireCSRF && !session.VerifyCSRF(s, r.Header.Get("X-Avari-CSRF")) {
		writeAuthError(w, http.StatusForbidden, "forbidden", "invalid CSRF token")
		return session.Session{}, "", false
	}
	return s, raw, true
}

// AuthenticateSessionRequest is used by the node HTTPS wrapper to allow
// session-authenticated Web/TMA requests alongside operator mTLS routes.
func (a *AuthService) AuthenticateSessionRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if !a.originAllowed(r) {
			return false
		}
	}
	s, _, err := a.sessionFromRequest(r)
	if err != nil {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		return session.VerifyCSRF(s, r.Header.Get("X-Avari-CSRF"))
	}
	return true
}

// AuthorizeSessionRequest validates session cookie authentication, trusted
// Origin and CSRF for the Node HTTPS wrapper's /api/v1/ session-scoped routes.
// It writes the contract error response itself: 401 unauthenticated for a
// missing, invalid or expired session, and 403 for untrusted Origin or bad
// CSRF. Turning an expired session into an empty 403 made clients interpret
// it as a grant refusal and keep stale cached session state.
func (a *AuthService) AuthorizeSessionRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if !a.checkMutationOrigin(w, r) {
			return false
		}
	}
	s, _, err := a.sessionFromRequest(r)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !session.VerifyCSRF(s, r.Header.Get("X-Avari-CSRF")) {
		writeAuthError(w, http.StatusForbidden, "forbidden", "invalid CSRF token")
		return false
	}
	return true
}

type loginLimiter struct {
	mu       sync.Mutex
	entries  map[string]limiterEntry
	now      func() time.Time
	maxFails int
	lock     time.Duration
}

type limiterEntry struct {
	fails     int
	lockedTil time.Time
}

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{entries: map[string]limiterEntry{}, now: now, maxFails: 5, lock: 30 * time.Second}
}

func (l *loginLimiter) allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	return e.lockedTil.IsZero() || !l.now().Before(e.lockedTil)
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	e.fails++
	if e.fails >= l.maxFails {
		e.lockedTil = l.now().Add(l.lock)
		e.fails = 0
	}
	l.entries[key] = e
	if len(l.entries) > 4096 {
		cutoff := l.now().Add(-l.lock)
		for k, v := range l.entries {
			if !v.lockedTil.IsZero() && v.lockedTil.Before(cutoff) {
				delete(l.entries, k)
			}
		}
	}
}

func (l *loginLimiter) success(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := splitHostPort(host); err == nil {
		return h
	}
	return host
}

func splitHostPort(s string) (string, string, error) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return "", "", errors.New("missing port")
	}
	return s[:i], s[i+1:], nil
}

func (a *AuthService) issueSession(ctx context.Context, w http.ResponseWriter, actorID, role string) (string, error) {
	raw, csrf, _, err := a.Sessions.Issue(ctx, actorID, role)
	if err != nil {
		return "", err
	}
	maxAge := a.AbsoluteTTL
	if maxAge <= 0 {
		maxAge = a.IdleTTL
	}
	if maxAge <= 0 {
		maxAge = 30 * time.Minute
	}
	http.SetCookie(w, session.NewCookie(raw, maxAge))
	return csrf, nil
}

// RegisterAuth mounts public authentication routes.
func RegisterAuth(mux *http.ServeMux, a *AuthService) error {
	if mux == nil || a == nil || a.Accounts == nil || a.Sessions == nil {
		return errors.New("auth service, accounts and sessions are required")
	}
	if a.limiter == nil {
		a.limiter = newLoginLimiter(a.now)
	}
	mux.HandleFunc("POST /api/v1/auth/register", a.registerPassword)
	mux.HandleFunc("POST /api/v1/auth/password/reset", a.requestPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password/login", a.loginPassword)
	mux.HandleFunc("POST /api/v1/auth/tma", a.loginTMA)
	mux.HandleFunc("POST /api/v1/auth/telegram/web", a.loginTelegramWeb)
	mux.HandleFunc("POST /api/v1/auth/telegram/bot/start", a.startTelegramBotLogin)
	mux.HandleFunc("POST /api/v1/auth/telegram/bot/exchange", a.exchangeTelegramBotLogin)
	mux.HandleFunc("POST /api/v1/self/telegram/link", a.linkTelegramSelf)
	mux.HandleFunc("POST /api/v1/self/telegram/link-token", a.createTelegramLinkToken)
	mux.HandleFunc("PATCH /api/v1/self/account", a.updateSelfAccount)
	mux.HandleFunc("GET /api/v1/self/mcp/tokens", a.listMCPTokens)
	mux.HandleFunc("POST /api/v1/self/mcp/tokens", a.createMCPToken)
	mux.HandleFunc("DELETE /api/v1/self/mcp/tokens/{id}", a.revokeMCPToken)
	mux.HandleFunc("POST /api/v1/auth/logout", a.logout)
	mux.HandleFunc("POST /api/v1/auth/passkey/login/challenge", a.passkeyChallenge)
	mux.HandleFunc("POST /api/v1/auth/passkey/login", a.passkeyLogin)
	mux.HandleFunc("POST /api/v1/auth/passkey/register/challenge", a.passkeyRegisterChallenge)
	mux.HandleFunc("POST /api/v1/auth/passkey/register", a.passkeyRegister)
	return nil
}

func (a *AuthService) loginPassword(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if input.Login == "" || len(input.Login) > 128 || input.Password == "" || len(input.Password) > 1024 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	key := input.Login + "|" + clientIP(r)
	if !a.limiter.allowed(key) {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "password_login", Outcome: "RateLimited"})
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts")
		return
	}
	acc, err := a.Accounts.FindByLogin(r.Context(), input.Login)
	if err != nil || acc.PasswordHash == "" {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "password_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "invalid login or password")
		return
	}
	ok, err := session.VerifyPassword(acc.PasswordHash, input.Password)
	if err != nil || !ok {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "password_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "invalid login or password")
		return
	}
	if a.rejectInactiveAccount(w, r, acc, "password_login") {
		a.limiter.fail(key)
		return
	}
	if rehash, err := session.NeedsRehash(acc.PasswordHash); err == nil && rehash {
		if encoded, err := session.HashPassword(input.Password); err == nil {
			_ = a.Accounts.SetPasswordHash(r.Context(), acc.ActorID, encoded)
		}
	}
	csrf, err := a.issueSession(r.Context(), w, acc.ActorID, acc.Role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
		return
	}
	a.limiter.success(key)
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "password_login", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

func (a *AuthService) loginTMA(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		InitData string `json:"init_data"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if input.InitData == "" || len(input.InitData) > 16384 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	values, err := url.ParseQuery(input.InitData)
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid init data")
		return
	}
	signaturePresent := false
	for _, value := range values["signature"] {
		if value != "" {
			signaturePresent = true
		}
	}
	hashPresent := false
	for _, value := range values["hash"] {
		if value != "" {
			hashPresent = true
		}
	}
	if !signaturePresent && !hashPresent {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid init data")
		return
	}
	var identity tma.Identity
	if signaturePresent {
		if a.TMA == nil {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
			writeAuthError(w, http.StatusForbidden, "invalid_init_data", "invalid init data")
			return
		}
		identity, err = a.TMA.Verify(input.InitData)
		if err != nil {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
			if errors.Is(err, tma.ErrExpired) {
				writeAuthError(w, http.StatusUnauthorized, "invalid_init_data", "init data expired")
			} else {
				writeAuthError(w, http.StatusForbidden, "invalid_init_data", "invalid init data")
			}
			return
		}
	} else {
		if a.Fallback == nil {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
			writeAuthError(w, http.StatusForbidden, "fallback_unavailable", "init data signature required")
			return
		}
		identity, err = a.Fallback.Verify(r.Context(), input.InitData)
		if err != nil {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
			if errors.Is(err, tma.ErrExpired) {
				writeAuthError(w, http.StatusUnauthorized, "invalid_init_data", "init data expired")
			} else {
				writeAuthError(w, http.StatusForbidden, "invalid_init_data", "invalid init data")
			}
			return
		}
	}
	replayKey := identity.QueryID
	if replayKey == "" {
		sum := sha256.Sum256([]byte(input.InitData))
		replayKey = hex.EncodeToString(sum[:])
	}
	maxAge := 5 * time.Minute
	if a.TMA != nil && a.TMA.MaxAge > 0 {
		maxAge = a.TMA.MaxAge
	}
	if err := a.Accounts.UseTMAReplayNow(r.Context(), replayKey, identity.AuthDate.Add(maxAge), a.now()); err != nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusForbidden, "invalid_init_data", "init data already used")
		return
	}
	acc, err := a.Accounts.FindByTelegramID(r.Context(), identity.UserID)
	if err != nil || (acc.Role != "user" && acc.Role != "admin") {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "tma_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusForbidden, "account_not_bound", "account is not bound")
		return
	}
	if a.rejectInactiveAccount(w, r, acc, "tma_login") {
		return
	}
	csrf, err := a.issueSession(r.Context(), w, acc.ActorID, acc.Role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "tma_login", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

func (a *AuthService) loginTelegramWeb(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		Data map[string]string `json:"data"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if len(input.Data) == 0 || len(input.Data) > 16 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if a.Fallback == nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_web_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusForbidden, "telegram_login_unavailable", "telegram login unavailable")
		return
	}
	identity, err := a.Fallback.VerifyTelegramLogin(r.Context(), input.Data)
	if err != nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_web_login", Outcome: "Denied"})
		if errors.Is(err, tma.ErrExpired) {
			writeAuthError(w, http.StatusUnauthorized, "invalid_telegram_data", "telegram authorization expired")
		} else {
			writeAuthError(w, http.StatusForbidden, "invalid_telegram_data", "invalid telegram authorization")
		}
		return
	}
	acc, err := a.Accounts.FindByTelegramID(r.Context(), identity.UserID)
	if err != nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_web_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusForbidden, "account_not_bound", "account is not bound")
		return
	}
	if a.rejectInactiveAccount(w, r, acc, "telegram_web_login") {
		return
	}
	csrf, err := a.issueSession(r.Context(), w, acc.ActorID, acc.Role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "telegram_web_login", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

// startTelegramBotLogin issues a one-time browser sign-in request for the
// Telegram bot deep link. The response contains the deep-link token and a
// separate poll token that never leaves the browser.
func (a *AuthService) startTelegramBotLogin(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct{}
	if !decodeRequest(w, r, &input) {
		return
	}
	started, err := a.Accounts.IssueTelegramLoginToken(r.Context(), a.now())
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "telegram login unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_login_token", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{
		"token":      started.Token,
		"poll_token": started.PollToken,
		"expires_at": started.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

// exchangeTelegramBotLogin polls a bot sign-in request. Pending requests
// answer 202; an approved request issues exactly one session and consumes the
// request. The separate poll token prevents a leaked deep link from being
// exchanged for a session.
func (a *AuthService) exchangeTelegramBotLogin(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		Token     string `json:"token"`
		PollToken string `json:"poll_token"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if input.Token == "" || len(input.Token) > 128 || input.PollToken == "" || len(input.PollToken) > 128 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	pending, acc, err := a.Accounts.ExchangeTelegramLoginToken(r.Context(), input.Token, input.PollToken, a.now())
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalid):
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		case errors.Is(err, accounts.ErrLoginTokenExpired):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_bot_login", Outcome: "Denied", Detail: "expired"})
			writeAuthError(w, http.StatusGone, "telegram_login_expired", "telegram login expired")
			return
		case errors.Is(err, accounts.ErrLoginTokenInvalid), errors.Is(err, accounts.ErrNotFound):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_bot_login", Outcome: "Denied", Detail: "invalid_token"})
			writeAuthError(w, http.StatusNotFound, "telegram_login_invalid", "telegram login invalid")
			return
		case errors.Is(err, accounts.ErrInactive):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "telegram_bot_login", Outcome: "Denied", Detail: "inactive"})
			writeAuthError(w, http.StatusForbidden, "account_not_active", "account is not active")
			return
		default:
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
			return
		}
	}
	if pending {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
		return
	}
	if a.rejectInactiveAccount(w, r, acc, "telegram_bot_login") {
		return
	}
	csrf, err := a.issueSession(r.Context(), w, acc.ActorID, acc.Role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "telegram_bot_login", Outcome: "Allowed", Detail: "bot_deep_link"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

// linkTelegramSelf binds a Telegram account verified by Telegram Login Widget
// callback data to the authenticated account. It never accepts a Telegram ID
// without valid callback signature, does not trust an actor_id from the body,
// and requires trusted Origin + CSRF like every session mutation.
func (a *AuthService) linkTelegramSelf(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Data map[string]string `json:"data"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if len(input.Data) == 0 || len(input.Data) > 16 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if a.Fallback == nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Denied", Detail: "unavailable"})
		writeAuthError(w, http.StatusForbidden, "telegram_login_unavailable", "telegram link unavailable")
		return
	}
	identity, err := a.Fallback.VerifyTelegramLogin(r.Context(), input.Data)
	if err != nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Denied", Detail: "invalid_data"})
		if errors.Is(err, tma.ErrExpired) {
			writeAuthError(w, http.StatusUnauthorized, "invalid_telegram_data", "telegram authorization expired")
		} else {
			writeAuthError(w, http.StatusForbidden, "invalid_telegram_data", "invalid telegram authorization")
		}
		return
	}
	acc, err := a.Accounts.FindByActor(r.Context(), s.ActorID)
	if err != nil {
		writeAuthError(w, http.StatusNotFound, "account_not_found", "account not found")
		return
	}
	if acc.TelegramUserID > 0 {
		if acc.TelegramUserID == identity.UserID {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Allowed"})
			writeJSON(w, http.StatusOK, map[string]bool{"telegram_bound": true})
			return
		}
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Denied", Detail: "already_bound"})
		writeAuthError(w, http.StatusConflict, "telegram_already_bound", "account already linked to another telegram account")
		return
	}
	if err := a.Accounts.BindTelegram(r.Context(), s.ActorID, identity.UserID); err != nil {
		if errors.Is(err, accounts.ErrConflict) {
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Denied", Detail: "already_linked"})
			writeAuthError(w, http.StatusConflict, "telegram_already_linked", "telegram account already linked")
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "telegram link failed")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]bool{"telegram_bound": true})
}

// createTelegramLinkToken issues a single-use deep-link token for the bot.
// The authenticated session, trusted Origin and CSRF header are required; the
// raw token is returned only once and stored by Node as a SHA-256 hash.
func (a *AuthService) createTelegramLinkToken(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	raw, expiresAt, err := a.Accounts.IssueTelegramLinkToken(r.Context(), s.ActorID, a.now())
	if err != nil {
		if errors.Is(err, accounts.ErrNotFound) {
			writeAuthError(w, http.StatusNotFound, "account_not_found", "account not found")
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "telegram link token unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "telegram_link_token", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{
		"token":      raw,
		"expires_at": expiresAt.UTC().Format(time.RFC3339),
	})
}

// updateSelfAccount changes the authenticated account's own display name.
// The actor is taken exclusively from the session cookie; no grant is needed
// because the route can only affect the caller. Requires trusted Origin and
// CSRF like every session mutation.
func (a *AuthService) updateSelfAccount(w http.ResponseWriter, r *http.Request) {
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Name *string `json:"name"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	if input.Name == nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "account_rename", Outcome: "Denied", Detail: "invalid"})
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	name := strings.TrimSpace(*input.Name)
	if err := a.Accounts.UpdateDisplayName(r.Context(), s.ActorID, name); err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalid):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "account_rename", Outcome: "Denied", Detail: "invalid"})
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid name")
		case errors.Is(err, accounts.ErrNotFound):
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "account_rename", Outcome: "Denied", Detail: "not_found"})
			writeAuthError(w, http.StatusNotFound, "account_not_found", "account not found")
		default:
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "account update failed")
		}
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "account_rename", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": s.ActorID, "name": name})
}

func (a *AuthService) logout(w http.ResponseWriter, r *http.Request) {
	s, raw, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	if err := a.Sessions.Revoke(r.Context(), raw); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "logout failed")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "logout", Outcome: "Allowed"})
	http.SetCookie(w, session.ClearCookie())
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (a *AuthService) passkeyChallenge(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	if a.Passkeys == nil {
		writeAuthError(w, http.StatusNotFound, "unavailable", "passkey unavailable")
		return
	}
	var input struct {
		Login string `json:"login"`
	}
	if !decodeRequest(w, r, &input) || input.Login == "" || len(input.Login) > 128 {
		if w.Header().Get("Content-Type") == "" {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		}
		return
	}
	if _, err := a.Accounts.FindByLogin(r.Context(), input.Login); err != nil {
		// Do not reveal account existence; still issue an unusable challenge.
	}
	ch, err := a.Passkeys.IssueChallenge("login", input.Login, "")
	if err != nil {
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "challenge unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"challenge_id": ch.ID, "challenge": ch.Challenge, "rp_id": a.Passkeys.RPID()})
}

func (a *AuthService) passkeyLogin(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	if a.Passkeys == nil {
		writeAuthError(w, http.StatusNotFound, "unavailable", "passkey unavailable")
		return
	}
	var input struct {
		ChallengeID       string `json:"challenge_id"`
		CredentialID      string `json:"credential_id"`
		ClientDataJSON    string `json:"client_data_json"`
		AuthenticatorData string `json:"authenticator_data"`
		Signature         string `json:"signature"`
		UserHandle        string `json:"user_handle"`
	}
	if !decodeRequest(w, r, &input) || input.ChallengeID == "" || input.CredentialID == "" {
		if w.Header().Get("Content-Type") == "" {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		}
		return
	}
	credID, err1 := base64.RawURLEncoding.DecodeString(input.CredentialID)
	cd, err2 := base64.RawURLEncoding.DecodeString(input.ClientDataJSON)
	ad, err3 := base64.RawURLEncoding.DecodeString(input.AuthenticatorData)
	sig, err4 := base64.RawURLEncoding.DecodeString(input.Signature)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	acc, err := a.Passkeys.CompleteLogin(r.Context(), input.ChallengeID, passkey.AssertionInput{CredentialID: credID, ClientDataJSON: cd, AuthenticatorData: ad, Signature: sig})
	if err != nil {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "passkey_login", Outcome: "Denied"})
		writeAuthError(w, http.StatusUnauthorized, "invalid_credentials", "invalid passkey assertion")
		return
	}
	if a.rejectInactiveAccount(w, r, acc, "passkey_login") {
		return
	}
	csrf, err := a.issueSession(r.Context(), w, acc.ActorID, acc.Role)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "session unavailable")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "passkey_login", Outcome: "Allowed"})
	writeJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

func (a *AuthService) passkeyRegisterChallenge(w http.ResponseWriter, r *http.Request) {
	if a.Passkeys == nil {
		writeAuthError(w, http.StatusNotFound, "unavailable", "passkey unavailable")
		return
	}
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	ch, err := a.Passkeys.IssueChallenge("register", "", s.ActorID)
	if err != nil {
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "challenge unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"challenge_id": ch.ID, "challenge": ch.Challenge, "rp_id": a.Passkeys.RPID()})
}

func (a *AuthService) passkeyRegister(w http.ResponseWriter, r *http.Request) {
	if a.Passkeys == nil {
		writeAuthError(w, http.StatusNotFound, "unavailable", "passkey unavailable")
		return
	}
	s, _, ok := a.AuthorizeSession(w, r, true)
	if !ok {
		return
	}
	var input struct {
		ChallengeID       string `json:"challenge_id"`
		ClientDataJSON    string `json:"client_data_json"`
		AttestationObject string `json:"attestation_object"`
	}
	if !decodeRequest(w, r, &input) || input.ChallengeID == "" {
		if w.Header().Get("Content-Type") == "" {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		}
		return
	}
	cd, err1 := base64.RawURLEncoding.DecodeString(input.ClientDataJSON)
	att, err2 := base64.RawURLEncoding.DecodeString(input.AttestationObject)
	if err1 != nil || err2 != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	cred, err := a.Passkeys.CompleteRegistration(r.Context(), input.ChallengeID, cd, att)
	if err != nil || cred.ActorID != s.ActorID {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid passkey registration")
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "passkey_register", Outcome: "Allowed"})
	writeJSON(w, http.StatusCreated, map[string]any{"credential_id": base64.RawURLEncoding.EncodeToString(cred.CredentialID)})
}
