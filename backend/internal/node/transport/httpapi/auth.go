package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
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

// AuthService wires Web Admin/Web ЛК/TMA authentication endpoints. It never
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
	// Optional composition used by session commands and client read routes.
	Store       *storage.Store
	Catalog     *catalog.Catalog
	Registry    *trust.SignedRegistry
	Freshness   *trust.Freshness
	NodeID      string
	ClusterID   string
	VerifyGrant func(context.Context, string, trust.SessionCommand, string) error
	// Admin domain store and profile reader used by session mutations and
	// profile-limit enforcement. Production composition always sets both.
	Admin    *admin.Store
	Profiles interface {
		ListProfileViewsForUser(context.Context, string) ([]storage.ProfileView, error)
	}
	// IssueBaselineGrants is configured by the Node composition with an
	// authority key and signs the baseline self-service grants on approval.
	IssueBaselineGrants func(context.Context, string, time.Time) error
}

type authErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	var body authErrorBody
	body.Error.Code = code
	body.Error.Message = message
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeAuthJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeAuthJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAuthError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "JSON required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	return true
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
	mux.HandleFunc("POST /api/v1/auth/password/login", a.loginPassword)
	mux.HandleFunc("POST /api/v1/auth/tma", a.loginTMA)
	mux.HandleFunc("POST /api/v1/auth/telegram/web", a.loginTelegramWeb)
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
	if !decodeAuthJSON(w, r, &input) {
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
	writeAuthJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

func (a *AuthService) loginTMA(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		InitData string `json:"init_data"`
	}
	if !decodeAuthJSON(w, r, &input) {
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
	if err != nil || acc.Role != "user" {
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
	writeAuthJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
}

func (a *AuthService) loginTelegramWeb(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		Data map[string]string `json:"data"`
	}
	if !decodeAuthJSON(w, r, &input) {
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
	writeAuthJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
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
	if !decodeAuthJSON(w, r, &input) || input.Login == "" || len(input.Login) > 128 {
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
	writeAuthJSON(w, http.StatusOK, map[string]any{"challenge_id": ch.ID, "challenge": ch.Challenge, "rp_id": a.Passkeys.RPID()})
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
	if !decodeAuthJSON(w, r, &input) || input.ChallengeID == "" || input.CredentialID == "" {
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
	writeAuthJSON(w, http.StatusOK, map[string]string{"actor_id": acc.ActorID, "role": acc.Role, "csrf_token": csrf})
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
	writeAuthJSON(w, http.StatusOK, map[string]any{"challenge_id": ch.ID, "challenge": ch.Challenge, "rp_id": a.Passkeys.RPID()})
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
	if !decodeAuthJSON(w, r, &input) || input.ChallengeID == "" {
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
	writeAuthJSON(w, http.StatusCreated, map[string]any{"credential_id": base64.RawURLEncoding.EncodeToString(cred.CredentialID)})
}
