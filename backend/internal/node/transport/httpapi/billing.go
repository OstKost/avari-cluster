package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/OstKost/avari-cluster/backend/internal/node/billing"
)

type billingHandler struct {
	service *billing.Service
	auth    V08Authorizer
}

// RegisterBilling adds M20 user and admin billing endpoints to a mux.
func RegisterBilling(mux *http.ServeMux, service *billing.Service, auth V08Authorizer) error {
	if mux == nil || service == nil || auth == nil {
		return errors.New("mux, billing service and authorizer are required")
	}
	h := &billingHandler{service: service, auth: auth}
	mux.HandleFunc("GET /api/v1/billing/balance", h.balance)
	mux.HandleFunc("GET /api/v1/billing/ledger", h.ownLedger)
	mux.HandleFunc("GET /api/v1/billing/statements/{period_id}", h.statement)
	mux.HandleFunc("GET /api/v1/billing/recommendation", h.recommendation)

	mux.HandleFunc("GET /api/v1/admin/billing/expenses", h.listExpenses)
	mux.HandleFunc("POST /api/v1/admin/billing/expenses", h.createExpense)
	mux.HandleFunc("GET /api/v1/admin/billing/expenses/{expense_id}", h.getExpense)
	mux.HandleFunc("PATCH /api/v1/admin/billing/expenses/{expense_id}", h.updateExpense)
	mux.HandleFunc("POST /api/v1/admin/billing/topups", h.topup)
	mux.HandleFunc("POST /api/v1/admin/billing/adjustments", h.adjustment)
	mux.HandleFunc("GET /api/v1/admin/billing/ledger", h.adminLedger)
	mux.HandleFunc("GET /api/v1/admin/billing/fund", h.fund)
	mux.HandleFunc("GET /api/v1/admin/billing/debts", h.debts)
	mux.HandleFunc("POST /api/v1/admin/billing/debt-notices/{notice_id}/ack", h.ackDebt)
	mux.HandleFunc("GET /api/v1/admin/billing/periods/{period_id}/preview", h.preview)
	mux.HandleFunc("POST /api/v1/admin/billing/periods/{period_id}/close", h.close)
	return nil
}

func writeBillingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrInvalid):
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
	case errors.Is(err, billing.ErrNotFound):
		writeV08Error(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, billing.ErrVersionConflict):
		writeV08Error(w, http.StatusConflict, "version_conflict", "version conflict")
	case errors.Is(err, billing.ErrOperationConflict):
		writeV08Error(w, http.StatusConflict, "operation_conflict", "operation conflict")
	case errors.Is(err, billing.ErrPeriodIncomplete):
		writeV08Error(w, http.StatusConflict, "period_incomplete", "usage period is incomplete")
	case errors.Is(err, billing.ErrPeriodClosed):
		writeV08Error(w, http.StatusConflict, "period_closed", "period is already closed")
	default:
		writeV08Error(w, http.StatusInternalServerError, "internal", "billing unavailable")
	}
}

func (h *billingHandler) balance(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:billing:read", "")
	if !ok {
		return
	}
	view, err := h.service.Balance(r.Context(), account)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func queryLimit(r *http.Request) (cursor, limit int, ok bool) {
	cursor, limit = 0, 50
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return 0, 0, false
		}
		cursor = v
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 || v > 200 {
			return 0, 0, false
		}
		limit = v
	}
	return cursor, limit, true
}

func (h *billingHandler) ownLedger(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:billing:read", "")
	if !ok {
		return
	}
	cursor, limit, ok := queryLimit(r)
	if !ok {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid cursor or limit")
		return
	}
	entries, err := h.service.Ledger(r.Context(), account, r.URL.Query().Get("period_id"), cursor, limit)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *billingHandler) statement(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	account, ok := authorizeV08(w, r, h.auth, "self:billing:read", "")
	if !ok {
		return
	}
	view, err := h.service.Statement(r.Context(), account, r.PathValue("period_id"))
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func (h *billingHandler) recommendation(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:billing:read", "")
	if !ok {
		return
	}
	view, err := h.service.Recommendation(r.Context(), account)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func (h *billingHandler) listExpenses(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	expenses, err := h.service.ListExpenses(r.Context())
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"expenses": expenses})
}

type createExpenseBody struct {
	OperationID string          `json:"operation_id"`
	Expense     billing.Expense `json:"expense"`
}

func (h *billingHandler) createExpense(w http.ResponseWriter, r *http.Request) {
	actor, ok := authorizeV08(w, r, h.auth, "billing:expense:write", "")
	if !ok {
		return
	}
	var body createExpenseBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	expense, created, err := h.service.CreateExpense(r.Context(), body.OperationID, body.Expense, actor)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeV08JSON(w, status, expense)
}

func (h *billingHandler) getExpense(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	expenses, err := h.service.ListExpenses(r.Context())
	if err != nil {
		writeBillingError(w, err)
		return
	}
	for _, e := range expenses {
		if e.ExpenseID == r.PathValue("expense_id") {
			writeV08JSON(w, http.StatusOK, e)
			return
		}
	}
	writeBillingError(w, billing.ErrNotFound)
}

type updateExpenseBody struct {
	OperationID     string `json:"operation_id"`
	ExpectedVersion int64  `json:"expected_version"`
	billing.ExpensePatch
}

func (h *billingHandler) updateExpense(w http.ResponseWriter, r *http.Request) {
	actor, ok := authorizeV08(w, r, h.auth, "billing:expense:write", "")
	if !ok {
		return
	}
	var body updateExpenseBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	if body.OperationID == "" || body.ExpectedVersion < 1 {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		return
	}
	expense, err := h.service.UpdateExpense(r.Context(), body.OperationID, r.PathValue("expense_id"), body.ExpectedVersion, body.ExpensePatch, actor)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, expense)
}

type topupBody struct {
	OperationID string `json:"operation_id"`
	billing.TopUpRequest
}

func (h *billingHandler) topup(w http.ResponseWriter, r *http.Request) {
	var body topupBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "billing:adjust", body.AccountID)
	if !ok {
		return
	}
	entry, created, err := h.service.RegisterTopUp(r.Context(), body.OperationID, actor, body.TopUpRequest)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeV08JSON(w, status, entry)
}

type adjustmentBody struct {
	OperationID string `json:"operation_id"`
	billing.AdjustmentRequest
}

func (h *billingHandler) adjustment(w http.ResponseWriter, r *http.Request) {
	var body adjustmentBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "billing:adjust", body.AccountID)
	if !ok {
		return
	}
	entry, created, err := h.service.RegisterAdjustment(r.Context(), body.OperationID, actor, body.AdjustmentRequest)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeV08JSON(w, status, entry)
}

func (h *billingHandler) adminLedger(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	cursor, limit, ok := queryLimit(r)
	if !ok {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid cursor or limit")
		return
	}
	entries, err := h.service.Ledger(r.Context(), r.URL.Query().Get("account_id"), r.URL.Query().Get("period_id"), cursor, limit)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *billingHandler) fund(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	period := r.URL.Query().Get("period_id")
	if period != "" && !validPeriodID(period) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	view, err := h.service.Fund(r.Context(), period)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func (h *billingHandler) debts(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	debts, err := h.service.Debts(r.Context())
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"debts": debts})
}

type ackBody struct {
	OperationID string `json:"operation_id"`
}

func (h *billingHandler) ackDebt(w http.ResponseWriter, r *http.Request) {
	var body ackBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "billing:read", "")
	if !ok {
		return
	}
	notice, err := h.service.AcknowledgeDebtNotice(r.Context(), body.OperationID, r.PathValue("notice_id"), actor)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, notice)
}

func (h *billingHandler) preview(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	if _, ok := authorizeV08(w, r, h.auth, "billing:read", ""); !ok {
		return
	}
	view, err := h.service.PreviewPeriod(r.Context(), r.PathValue("period_id"))
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

type closeBody struct {
	OperationID     string `json:"operation_id"`
	ExpectedVersion int64  `json:"expected_version"`
	Confirm         bool   `json:"confirm"`
}

func (h *billingHandler) close(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "billing:close", "")
	if !ok {
		return
	}
	var body closeBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	result, err := h.service.ClosePeriod(r.Context(), billing.CloseRequest{
		PeriodID: r.PathValue("period_id"), OperationID: body.OperationID,
		ExpectedVersion: body.ExpectedVersion, ActorID: actor, Confirm: body.Confirm,
	})
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, result)
}
