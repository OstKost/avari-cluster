package httpapi

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
)

var (
	registrationLoginPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{2,127}$`)
	errRegistrationConflict  = errors.New("registration already decided")
)

// RegistrationRequestView is the Admin registration request projection.
// It matches the existing client AccessRequest shape (status New/Approved/
// Rejected) without exposing password hashes or internal audit details.
type RegistrationRequestView struct {
	ID            string `json:"id"`
	Subject       string `json:"subject"`
	Username      string `json:"username,omitempty"`
	Name          string `json:"name,omitempty"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	CreatedAt     string `json:"created_at"`
	DecidedAt     string `json:"decided_at,omitempty"`
	DecidedBy     string `json:"decided_by,omitempty"`
	Reason        string `json:"reason,omitempty"`
	RequestedRole string `json:"requested_role,omitempty"`
}

func registrationView(a accounts.Account) RegistrationRequestView {
	status := "New"
	switch a.Status {
	case accounts.StatusActive:
		status = "Approved"
	case accounts.StatusRejected:
		status = "Rejected"
	}
	subject := a.DisplayName
	if subject == "" {
		subject = a.Login
	}
	view := RegistrationRequestView{
		ID: a.ActorID, Subject: subject, Username: a.Login, Name: a.DisplayName,
		Kind: "registration", Status: status, RequestedRole: "user",
		CreatedAt: time.Unix(a.CreatedAt, 0).UTC().Format(time.RFC3339),
	}
	if a.DecidedAt > 0 {
		view.DecidedAt = time.Unix(a.DecidedAt, 0).UTC().Format(time.RFC3339)
	}
	view.DecidedBy = a.DecidedBy
	view.Reason = a.DecisionReason
	return view
}

func (a *AuthService) listRegistrationRequests(ctx context.Context) ([]RegistrationRequestView, error) {
	accountsList, err := a.Accounts.ListRegistrations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RegistrationRequestView, 0, len(accountsList))
	for _, account := range accountsList {
		out = append(out, registrationView(account))
	}
	return out, nil
}

func passwordResetView(r accounts.PasswordReset) RegistrationRequestView {
	status := "New"
	switch r.Status {
	case accounts.PasswordResetApproved:
		status = "Approved"
	case accounts.PasswordResetRejected:
		status = "Rejected"
	}
	subject := r.DisplayName
	if subject == "" {
		subject = r.Login
	}
	view := RegistrationRequestView{
		ID: r.RequestID, Subject: subject, Username: r.Login, Name: r.DisplayName,
		Kind: "password_reset", Status: status,
		CreatedAt: time.Unix(r.CreatedAt, 0).UTC().Format(time.RFC3339),
	}
	if r.DecidedAt > 0 {
		view.DecidedAt = time.Unix(r.DecidedAt, 0).UTC().Format(time.RFC3339)
	}
	view.DecidedBy = r.DecidedBy
	view.Reason = r.DecisionReason
	return view
}

// listRequests merges self-registration requests and password reset requests
// for the shared Admin/TMA requests view. Passwords and hashes are never
// projected.
func (a *AuthService) listRequests(ctx context.Context) ([]RegistrationRequestView, error) {
	registrations, err := a.Accounts.ListRegistrations(ctx)
	if err != nil {
		return nil, err
	}
	resets, err := a.Accounts.ListPasswordResets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RegistrationRequestView, 0, len(registrations)+len(resets))
	for _, account := range registrations {
		out = append(out, registrationView(account))
	}
	for _, reset := range resets {
		out = append(out, passwordResetView(reset))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}

// ListRequests exposes the safe registration/password-reset request projection
// for adapters such as the MCP transport. Passwords and hashes are never
// projected.
func (a *AuthService) ListRequests(ctx context.Context) ([]RegistrationRequestView, error) {
	return a.listRequests(ctx)
}

// registerPassword is the public self-registration endpoint. It always
// returns the same generic Pending response for valid attempts, including
// duplicate logins, to avoid account enumeration. No session is issued.
func (a *AuthService) registerPassword(w http.ResponseWriter, r *http.Request) {
	if !a.checkOriginIfPresent(w, r) {
		return
	}
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if !decodeRequest(w, r, &input) {
		return
	}
	login := strings.TrimSpace(input.Login)
	name := strings.TrimSpace(input.Name)
	if !registrationLoginPattern.MatchString(login) || len(input.Password) > 1024 || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n\t") {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration request")
		return
	}
	key := "register|" + login + "|" + clientIP(r)
	if !a.limiter.allowed(key) {
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "register", Outcome: "RateLimited"})
		writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many registration attempts")
		return
	}
	if err := session.ValidatePasswordPolicy(input.Password, login); err != nil {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "register", Outcome: "Denied", Detail: "weak_password"})
		writeAuthError(w, http.StatusBadRequest, "weak_password", "password does not meet policy: 6-256 characters, at least one letter and one digit")
		return
	}
	if _, err := a.Accounts.FindByLogin(r.Context(), login); err == nil {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "register", Outcome: "Denied", Detail: "duplicate"})
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
		return
	} else if !errors.Is(err, accounts.ErrNotFound) {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "registration unavailable")
		return
	}
	hash, err := session.HashPassword(input.Password)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "registration unavailable")
		return
	}
	actorID := "reg-" + rand.Text()
	if err := a.Accounts.CreatePending(r.Context(), accounts.Account{ActorID: actorID, Login: login, PasswordHash: hash, DisplayName: name}); err != nil {
		if errors.Is(err, accounts.ErrConflict) {
			a.limiter.fail(key)
			_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "register", Outcome: "Denied", Detail: "duplicate"})
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "registration unavailable")
		return
	}
	a.limiter.success(key)
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: actorID, Action: "register", Outcome: "Pending"})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
}

// rejectInactiveAccount prevents pending/rejected self-registrations from
// logging in through password, TMA or passkey until approved.
func (a *AuthService) rejectInactiveAccount(w http.ResponseWriter, r *http.Request, acc accounts.Account, loginAction string) bool {
	switch acc.Status {
	case "", accounts.StatusActive:
		return false
	case accounts.StatusPending:
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: loginAction, Outcome: "Denied", Detail: "registration_pending"})
		writeAuthError(w, http.StatusForbidden, "registration_pending", "account registration is pending approval")
		return true
	default:
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: acc.ActorID, Action: loginAction, Outcome: "Denied", Detail: "registration_rejected"})
		writeAuthError(w, http.StatusForbidden, "registration_rejected", "account registration was rejected")
		return true
	}
}

func (a *AuthService) decideRegistration(ctx context.Context, adminActor, requestID, decision, reason, role string) (accounts.Account, error) {
	if requestID == "" || len(requestID) > 128 || adminActor == "" {
		return accounts.Account{}, accounts.ErrInvalid
	}
	acc, err := a.Accounts.FindByActor(ctx, requestID)
	if errors.Is(err, accounts.ErrNotFound) || (err == nil && !acc.SelfRegistered) {
		return accounts.Account{}, accounts.ErrNotFound
	}
	if err != nil {
		return accounts.Account{}, err
	}
	switch decision {
	case "approve":
		if role != "" && role != "user" {
			return accounts.Account{}, accounts.ErrInvalid
		}
		if acc.Status == accounts.StatusRejected {
			return accounts.Account{}, errRegistrationConflict
		}
		updated, err := a.Accounts.DecideRegistration(ctx, acc.ActorID, true, reason, adminActor)
		if errors.Is(err, accounts.ErrConflict) {
			return accounts.Account{}, errRegistrationConflict
		}
		if err != nil {
			return accounts.Account{}, err
		}
		_ = a.Accounts.RecordAudit(ctx, accounts.AuditEvent{ActorID: adminActor, Action: "registration_decided", Outcome: "Approved", Detail: "request=" + acc.ActorID})
		return updated, nil
	case "reject":
		if acc.Status == accounts.StatusActive {
			return accounts.Account{}, errRegistrationConflict
		}
		updated, err := a.Accounts.DecideRegistration(ctx, acc.ActorID, false, reason, adminActor)
		if errors.Is(err, accounts.ErrConflict) {
			return accounts.Account{}, errRegistrationConflict
		}
		if err != nil {
			return accounts.Account{}, err
		}
		_ = a.Accounts.RecordAudit(ctx, accounts.AuditEvent{ActorID: adminActor, Action: "registration_decided", Outcome: "Rejected", Detail: "request=" + acc.ActorID})
		return updated, nil
	default:
		return accounts.Account{}, accounts.ErrInvalid
	}
}

func (a *AuthService) decidePasswordReset(ctx context.Context, adminActor, requestID, decision, reason, role string) (accounts.PasswordReset, error) {
	if requestID == "" || len(requestID) > 128 || adminActor == "" || (decision != "approve" && decision != "reject") {
		return accounts.PasswordReset{}, accounts.ErrInvalid
	}
	if decision == "approve" && role != "" {
		return accounts.PasswordReset{}, accounts.ErrInvalid
	}
	if decision == "reject" && reason == "" {
		return accounts.PasswordReset{}, accounts.ErrInvalid
	}
	updated, changed, err := a.Accounts.DecidePasswordReset(ctx, requestID, decision == "approve", reason, adminActor)
	if errors.Is(err, accounts.ErrConflict) || errors.Is(err, accounts.ErrInactive) {
		return accounts.PasswordReset{}, errRegistrationConflict
	}
	if err != nil {
		return accounts.PasswordReset{}, err
	}
	if decision == "approve" && changed {
		if err := a.Sessions.RevokeActor(ctx, updated.ActorID); err != nil {
			return accounts.PasswordReset{}, err
		}
	}
	outcome := "Rejected"
	if decision == "approve" {
		outcome = "Approved"
	}
	_ = a.Accounts.RecordAudit(ctx, accounts.AuditEvent{ActorID: adminActor, Action: "password_reset_decided", Outcome: outcome, Detail: "request=" + updated.RequestID})
	return updated, nil
}

// decideAnyRequest routes a decision to a self-registration request or a
// password reset request by id. Registration request ids are actor ids and
// password reset ids use a distinct reset- prefix.
func (a *AuthService) decideAnyRequest(ctx context.Context, adminActor, requestID, decision, reason, role string) (RegistrationRequestView, error) {
	acc, err := a.Accounts.FindByActor(ctx, requestID)
	if err == nil {
		if !acc.SelfRegistered {
			return RegistrationRequestView{}, accounts.ErrNotFound
		}
		updated, err := a.decideRegistration(ctx, adminActor, requestID, decision, reason, role)
		if err != nil {
			return RegistrationRequestView{}, err
		}
		return registrationView(updated), nil
	}
	if !errors.Is(err, accounts.ErrNotFound) {
		return RegistrationRequestView{}, err
	}
	updated, err := a.decidePasswordReset(ctx, adminActor, requestID, decision, reason, role)
	if err != nil {
		return RegistrationRequestView{}, err
	}
	return passwordResetView(updated), nil
}
