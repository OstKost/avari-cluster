package httpapi

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
)

var (
	registrationLoginPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{2,127}$`)
	errRegistrationConflict  = errors.New("registration already decided")
	errRegistrationIssuer    = errors.New("registration grant issuer unavailable")
)

// registrationRequestView is the Web Admin registration request projection.
// It matches the existing client AccessRequest shape (status New/Approved/
// Rejected) without exposing password hashes or internal audit details.
type registrationRequestView struct {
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
	RequestedRole string `json:"requested_role"`
}

func registrationView(a accounts.Account) registrationRequestView {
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
	view := registrationRequestView{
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

func (a *AuthService) listRegistrationRequests(ctx context.Context) ([]registrationRequestView, error) {
	accountsList, err := a.Accounts.ListRegistrations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]registrationRequestView, 0, len(accountsList))
	for _, account := range accountsList {
		out = append(out, registrationView(account))
	}
	return out, nil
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
	if !decodeAuthJSON(w, r, &input) {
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
		writeAuthError(w, http.StatusBadRequest, "weak_password", "password does not meet policy: 12-256 characters, letters and at least one non-letter character")
		return
	}
	if _, err := a.Accounts.FindByLogin(r.Context(), login); err == nil {
		a.limiter.fail(key)
		_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{Action: "register", Outcome: "Denied", Detail: "duplicate"})
		writeAuthJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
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
			writeAuthJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
			return
		}
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "registration unavailable")
		return
	}
	a.limiter.success(key)
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: actorID, Action: "register", Outcome: "Pending"})
	writeAuthJSON(w, http.StatusAccepted, map[string]string{"status": "Pending"})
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
		if a.IssueBaselineGrants == nil {
			return accounts.Account{}, errRegistrationIssuer
		}
		if err := a.IssueBaselineGrants(ctx, acc.ActorID, a.now()); err != nil {
			return accounts.Account{}, errRegistrationIssuer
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
