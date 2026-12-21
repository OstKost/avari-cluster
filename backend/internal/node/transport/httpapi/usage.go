package httpapi

import (
	"errors"
	"net/http"

	"github.com/OstKost/avari-cluster/backend/internal/node/usage"
)

type usageHandler struct {
	service *usage.Service
	auth    V08Authorizer
}

// RegisterUsage adds M19 usage read/reconcile endpoints to an existing mux.
func RegisterUsage(mux *http.ServeMux, service *usage.Service, auth V08Authorizer) error {
	if mux == nil || service == nil || auth == nil {
		return errors.New("mux, usage service and authorizer are required")
	}
	h := &usageHandler{service: service, auth: auth}
	mux.HandleFunc("GET /api/v1/usage/periods/{period_id}", h.own)
	mux.HandleFunc("GET /api/v1/admin/usage/periods/{period_id}", h.admin)
	mux.HandleFunc("POST /api/v1/admin/usage/periods/{period_id}/reconcile", h.reconcile)
	return nil
}

func (h *usageHandler) own(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	accountID, ok := authorizeV08(w, r, h.auth, "self:usage:read", "")
	if !ok {
		return
	}
	view, err := h.service.OwnPeriod(r.Context(), accountID, r.PathValue("period_id"))
	if err != nil {
		if errors.Is(err, usage.ErrInvalid) {
			writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
			return
		}
		writeV08Error(w, http.StatusInternalServerError, "internal", "usage unavailable")
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func (h *usageHandler) admin(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	if _, ok := authorizeV08(w, r, h.auth, "usage:read", ""); !ok {
		return
	}
	view, err := h.service.AdminPeriod(r.Context(), r.PathValue("period_id"))
	if err != nil {
		if errors.Is(err, usage.ErrInvalid) {
			writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
			return
		}
		writeV08Error(w, http.StatusInternalServerError, "internal", "usage unavailable")
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

type usageReconcileBody struct {
	OperationID     string                      `json:"operation_id"`
	ExpectedVersion int64                       `json:"expected_version"`
	Adjustments     []usage.ReconcileAdjustment `json:"adjustments"`
}

func (h *usageHandler) reconcile(w http.ResponseWriter, r *http.Request) {
	if !validPeriodID(r.PathValue("period_id")) {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid period_id")
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "usage:reconcile", "")
	if !ok {
		return
	}
	var body usageReconcileBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	if body.OperationID == "" || body.ExpectedVersion < 0 || len(body.Adjustments) == 0 {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		return
	}
	result, err := h.service.Reconcile(r.Context(), usage.ReconcileRequest{
		PeriodID: r.PathValue("period_id"), OperationID: body.OperationID,
		ExpectedVersion: body.ExpectedVersion, ActorID: actor, Adjustments: body.Adjustments,
	})
	if err != nil {
		switch {
		case errors.Is(err, usage.ErrInvalid):
			writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		case errors.Is(err, usage.ErrPeriodConflict):
			writeV08Error(w, http.StatusConflict, "version_conflict", "period version conflict")
		default:
			writeV08Error(w, http.StatusInternalServerError, "internal", "reconcile unavailable")
		}
		return
	}
	writeV08JSON(w, http.StatusOK, result)
}
