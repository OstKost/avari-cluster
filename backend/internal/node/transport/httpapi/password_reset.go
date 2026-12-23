package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
)

// requestPasswordReset is the public password reset endpoint. The caller
// proposes a new password for an existing active login; an administrator must
// approve the request before the password changes. Valid requests always get
// the same generic Pending response (including unknown or inactive logins) to
// avoid account enumeration. Only the Argon2id hash is stored in auth.db; the
// old password stays valid until approval, and approval revokes all sessions.
func (a *AuthService) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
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
	login := strings.TrimSpace(input.Login)
	if !registrationLoginPattern.MatchString(login) || len(input.Password) > 1024 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid password reset request")
		return
	}
	key := "reset|" + login + "|" + clientIP(r)
	if !a.limiter.allowed(key) {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "password_reset_request", Outcome: "RateLimited"})
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many password reset attempts")
		return
	}
	if err := session.ValidatePasswordPolicy(input.Password, login); err != nil {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "password_reset_request", Outcome: "Denied", Detail: "weak_password"})
		writeAuthError(w, http.StatusBadRequest, "weak_password", "password does not meet policy: 6-256 characters, at least one letter and one digit")
		return
	}
	acc, err := a.Accounts.FindByLogin(r.Context(), login)
	if errors.Is(err, accounts.ErrNotFound) {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "password_reset_request", Outcome: "Denied", Detail: "unknown_account"})
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
		return
	}
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "password reset unavailable")
		return
	}
	if acc.Status != accounts.StatusActive {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "password_reset_request", Outcome: "Denied", Detail: "account_not_active"})
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
		return
	}
	hash, err := session.HashPassword(input.Password)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "password reset unavailable")
		return
	}
	reset, err := a.Accounts.CreatePasswordReset(r.Context(), acc.ActorID, hash)
	if err != nil {
		if errors.Is(err, accounts.ErrInactive) || errors.Is(err, accounts.ErrNotFound) {
			a.limiter.fail(key)
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "password_reset_request", Outcome: "Denied", Detail: "account_not_active"})
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "password reset unavailable")
		return
	}
	a.limiter.success(key)
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: "password_reset_request", Outcome: "Pending", Detail: "request=" + reset.RequestID})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
}
