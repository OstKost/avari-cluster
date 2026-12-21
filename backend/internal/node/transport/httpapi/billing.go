package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

type billingAttempt struct {
	start time.Time
	count int
}

func (a *AuthService) allowBillingSubmit(actorID string) bool {
	if actorID == "" {
		return false
	}
	limit := a.BillingRateLimit
	if limit <= 0 {
		limit = 5
	}
	window := a.BillingRateWindow
	if window <= 0 {
		window = 5 * time.Minute
	}
	now := a.now()
	a.billingMu.Lock()
	defer a.billingMu.Unlock()
	if a.billingHits == nil {
		a.billingHits = make(map[string]billingAttempt)
	}
	attempt, ok := a.billingHits[actorID]
	if !ok || !now.Before(attempt.start.Add(window)) {
		attempt = billingAttempt{start: now}
	}
	if attempt.count >= limit {
		a.billingHits[actorID] = attempt
		return false
	}
	attempt.count++
	a.billingHits[actorID] = attempt
	if len(a.billingHits) > 4096 {
		for key, value := range a.billingHits {
			if !now.Before(value.start.Add(window)) {
				delete(a.billingHits, key)
			}
		}
	}
	return true
}

func (c *ClientAPI) registerBillingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/self/billing", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if s.Role != "user" {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requireGrant(w, r, s, "self:balance:read") {
			return
		}
		status, err := c.Store.BillingSelfStatus(r.Context(), c.NodeID, s.ActorID, c.now().UTC())
		if err != nil {
			writeBillingStoreError(w, err)
			return
		}
		writeClientJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("GET /api/v1/billing/payments/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		admin := adminRole(s.Role)
		if admin {
			if !c.requireGrant(w, r, s, "billing:read") {
				return
			}
		} else if s.Role == "user" {
			if !c.requireGrant(w, r, s, "self:balance:read") {
				return
			}
		} else {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		payment, err := c.Store.BillingPaymentByID(r.Context(), id)
		if err != nil {
			writeBillingStoreError(w, err)
			return
		}
		if !admin && payment.ActorID != s.ActorID {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		writeClientJSON(w, http.StatusOK, payment)
	})
	mux.HandleFunc("GET /api/v1/billing", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requireGrant(w, r, s, "billing:read") {
			return
		}
		overview, err := c.Store.BillingAdminOverview(r.Context(), c.NodeID, c.now().UTC())
		if err != nil {
			writeBillingStoreError(w, err)
			return
		}
		writeClientJSON(w, http.StatusOK, overview)
	})
	mux.HandleFunc("GET /api/v1/billing/audit", func(w http.ResponseWriter, r *http.Request) {
		s, ok := c.session(w, r)
		if !ok {
			return
		}
		if !adminRole(s.Role) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			return
		}
		if !c.requireGrant(w, r, s, "billing:read") {
			return
		}
		var after int64
		if raw := r.URL.Query().Get("after"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid after")
				return
			}
			after = n
		}
		entries, err := c.Store.BillingAudit(r.Context(), after, 100)
		if err != nil {
			writeBillingStoreError(w, err)
			return
		}
		writeClientJSON(w, http.StatusOK, map[string]any{"owner_id": c.NodeID, "entries": entries})
	})
}

func writeBillingStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrBillingInvalid):
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, storage.ErrBillingConflict):
		writeAuthError(w, http.StatusConflict, "conflict", "operation ID conflict")
	case errors.Is(err, storage.ErrBillingNotPending):
		writeAuthError(w, http.StatusConflict, "conflict", "payment already reviewed")
	case errors.Is(err, storage.ErrBillingPending):
		writeAuthError(w, http.StatusConflict, "conflict", "pending payment already exists")
	case errors.Is(err, storage.ErrBillingNotFound):
		writeAuthError(w, http.StatusNotFound, "not_found", "payment not found")
	case errors.Is(err, storage.ErrNotFound):
		writeAuthError(w, http.StatusNotFound, "not_found", "not found")
	default:
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "billing unavailable")
	}
}

// writeBillingSessionError keeps the existing session/commands error envelope
// (Error{error:string}) for the statuses already documented in v5/v6 OpenAPI:
// 400/404/409. Newer statuses (403/429/5xx) use the AuthError envelope.
func writeBillingSessionError(w http.ResponseWriter, status int, message string) {
	write(w, status, response{Error: message})
}

func writeBillingSessionStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrBillingInvalid):
		writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
	case errors.Is(err, storage.ErrBillingConflict):
		writeBillingSessionError(w, http.StatusConflict, "operation ID conflict")
	case errors.Is(err, storage.ErrBillingNotPending):
		writeBillingSessionError(w, http.StatusConflict, "payment already reviewed")
	case errors.Is(err, storage.ErrBillingPending):
		writeBillingSessionError(w, http.StatusConflict, "pending payment already exists")
	case errors.Is(err, storage.ErrBillingNotFound):
		writeBillingSessionError(w, http.StatusNotFound, "payment not found")
	case errors.Is(err, storage.ErrNotFound):
		writeBillingSessionError(w, http.StatusNotFound, "not found")
	default:
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "billing unavailable")
	}
}

func writeBillingApplied(w http.ResponseWriter, operationID string, paymentID *int64) {
	body := map[string]any{"operation_id": operationID, "status": "Applied"}
	if paymentID != nil {
		body["payment_id"] = *paymentID
	}
	writeAuthJSON(w, http.StatusOK, body)
}

func (a *AuthService) recordBillingAudit(r *http.Request, actorID, action, outcome, detail string) {
	if a == nil || a.Accounts == nil {
		return
	}
	_ = a.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: actorID, Action: action, Outcome: outcome, Detail: detail})
}

type billingPayPayload struct {
	AmountKopecks int64  `json:"amount_kopecks"`
	Note          string `json:"note"`
}

type billingSnoozePayload struct {
	Days int `json:"days"`
}

type billingReviewPayload struct {
	PaymentID int64  `json:"payment_id"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
}

type billingManualPayload struct {
	ActorID       string `json:"actor_id"`
	AmountKopecks int64  `json:"amount_kopecks"`
	Note          string `json:"note"`
	PeriodDays    int    `json:"period_days"`
}

type billingConfigurePayload struct {
	Currency                 string `json:"currency"`
	RecommendedAmountKopecks int64  `json:"recommended_amount_kopecks"`
	PeriodDays               int    `json:"period_days"`
	SBPPhone                 string `json:"sbp_phone"`
	SBPBank                  string `json:"sbp_bank"`
	PaymentNote              string `json:"payment_note"`
}

// dispatchBillingSessionCommand executes billing actions synchronously inside
// the already authenticated session+CSRF+grant v3 pipeline. The caller has
// verified grant scope, actor binding, payload digest and (for critical admin
// actions) fresh trust before this handler is called. A successful local
// ledger mutation returns 200 {"operation_id","status":"Applied"} so the
// standard OperationTracker records it as terminal without polling.
func dispatchBillingSessionCommand(w http.ResponseWriter, r *http.Request, auth *AuthService, s session.Session, action, opID string, payload json.RawMessage) bool {
	if auth == nil || auth.NodeID == "" || auth.Store == nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "billing unavailable")
		return true
	}
	adminAction := action == "billing:review" || action == "billing:adjust" || action == "billing:configure"
	if adminAction && !adminRole(s.Role) {
		writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
		return true
	}
	if !adminAction && s.Role != "user" {
		writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
		return true
	}
	now := auth.now().UTC()
	switch action {
	case "self:billing:pay":
		var input billingPayPayload
		if !decodeStrict(payload, &input) {
			writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
			return true
		}
		if !auth.allowBillingSubmit(s.ActorID) {
			auth.recordBillingAudit(r, s.ActorID, "billing_payment_submit", "RateLimited", "")
			writeAuthError(w, http.StatusTooManyRequests, "rate_limited", "too many payment submissions")
			return true
		}
		payment, _, err := auth.Store.BillingSubmitPayment(r.Context(), auth.NodeID, s.ActorID, opID, input.AmountKopecks, input.Note, now)
		if err != nil {
			writeBillingSessionStoreError(w, err)
			return true
		}
		auth.recordBillingAudit(r, s.ActorID, "billing_payment_submit", "Allowed", "payment_id="+strconv.FormatInt(payment.ID, 10))
		writeBillingApplied(w, opID, &payment.ID)
	case "self:billing:snooze":
		var input billingSnoozePayload
		if !decodeStrict(payload, &input) {
			writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
			return true
		}
		if _, _, err := auth.Store.BillingSnooze(r.Context(), auth.NodeID, s.ActorID, opID, input.Days, now); err != nil {
			writeBillingSessionStoreError(w, err)
			return true
		}
		auth.recordBillingAudit(r, s.ActorID, "billing_reminder_snooze", "Allowed", "")
		writeBillingApplied(w, opID, nil)
	case "billing:review":
		var input billingReviewPayload
		if !decodeStrict(payload, &input) {
			writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
			return true
		}
		payment, _, err := auth.Store.BillingReviewPayment(r.Context(), auth.NodeID, s.ActorID, input.PaymentID, opID, input.Decision, input.Reason, now)
		if err != nil {
			writeBillingSessionStoreError(w, err)
			return true
		}
		auditAction := "billing_payment_confirmed"
		if input.Decision == "reject" {
			auditAction = "billing_payment_rejected"
		}
		auth.recordBillingAudit(r, s.ActorID, auditAction, "Allowed", "payment_id="+strconv.FormatInt(payment.ID, 10))
		writeBillingApplied(w, opID, &payment.ID)
	case "billing:adjust":
		var input billingManualPayload
		if !decodeStrict(payload, &input) {
			writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
			return true
		}
		if auth.Accounts != nil {
			if _, err := auth.Accounts.FindByActor(r.Context(), input.ActorID); err != nil {
				if errors.Is(err, accounts.ErrNotFound) {
					writeBillingSessionError(w, http.StatusNotFound, "actor not found")
				} else {
					writeAuthError(w, http.StatusInternalServerError, "unavailable", "accounts unavailable")
				}
				return true
			}
		}
		payment, _, err := auth.Store.BillingRecordManualPayment(r.Context(), auth.NodeID, s.ActorID, opID, input.ActorID, input.AmountKopecks, input.Note, input.PeriodDays, now)
		if err != nil {
			writeBillingSessionStoreError(w, err)
			return true
		}
		auth.recordBillingAudit(r, s.ActorID, "billing_payment_recorded_admin", "Allowed", "payment_id="+strconv.FormatInt(payment.ID, 10))
		writeBillingApplied(w, opID, &payment.ID)
	case "billing:configure":
		var input billingConfigurePayload
		if !decodeStrict(payload, &input) {
			writeBillingSessionError(w, http.StatusBadRequest, "invalid request")
			return true
		}
		if _, _, err := auth.Store.BillingUpdateSettings(r.Context(), auth.NodeID, s.ActorID, opID, storage.BillingSettingsUpdate{
			Currency: input.Currency, RecommendedAmountKopecks: input.RecommendedAmountKopecks,
			PeriodDays: input.PeriodDays, SBPPhone: input.SBPPhone, SBPBank: input.SBPBank, PaymentNote: input.PaymentNote,
		}, now); err != nil {
			writeBillingSessionStoreError(w, err)
			return true
		}
		auth.recordBillingAudit(r, s.ActorID, "billing_settings_updated", "Allowed", "")
		writeBillingApplied(w, opID, nil)
	default:
		writeBillingSessionError(w, http.StatusBadRequest, "unsupported billing action")
	}
	return true
}
