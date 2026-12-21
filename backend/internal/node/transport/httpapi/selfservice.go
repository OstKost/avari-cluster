package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/selfservice"
)

type selfServiceHandler struct {
	service *selfservice.Service
	auth    V08Authorizer
}

// RegisterSelfService adds M21 self-service and admin limit/request endpoints.
func RegisterSelfService(mux *http.ServeMux, service *selfservice.Service, auth V08Authorizer) error {
	if mux == nil || service == nil || auth == nil {
		return errors.New("mux, self-service service and authorizer are required")
	}
	h := &selfServiceHandler{service: service, auth: auth}
	mux.HandleFunc("GET /api/v1/self-service/limits", h.limits)
	mux.HandleFunc("POST /api/v1/self-service/profiles", h.createProfile)
	mux.HandleFunc("GET /api/v1/self-service/requests", h.ownRequests)
	mux.HandleFunc("POST /api/v1/self-service/requests", h.createRequest)
	mux.HandleFunc("GET /api/v1/self-service/requests/{request_id}", h.ownRequest)

	mux.HandleFunc("GET /api/v1/admin/self-service/limits/{account_id}", h.adminLimit)
	mux.HandleFunc("PUT /api/v1/admin/self-service/limits/{account_id}", h.adminUpdateLimit)
	mux.HandleFunc("GET /api/v1/admin/self-service/requests", h.adminRequests)
	mux.HandleFunc("POST /api/v1/admin/self-service/requests/{request_id}/decide", h.adminDecide)
	return nil
}

func writeSelfServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, selfservice.ErrInvalid):
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
	case errors.Is(err, selfservice.ErrNotFound):
		writeV08Error(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, selfservice.ErrLimitExceeded):
		writeV08Error(w, http.StatusConflict, "limit_exceeded", "profile limit exceeded")
	case errors.Is(err, selfservice.ErrVersionConflict):
		writeV08Error(w, http.StatusConflict, "version_conflict", "version conflict")
	case errors.Is(err, selfservice.ErrOperationConflict):
		writeV08Error(w, http.StatusConflict, "operation_conflict", "operation conflict")
	case errors.Is(err, selfservice.ErrReservationClosed):
		writeV08Error(w, http.StatusConflict, "reservation_closed", "reservation is already finalized")
	case errors.Is(err, selfservice.ErrRequestDecided):
		writeV08Error(w, http.StatusConflict, "request_decided", "request is already decided")
	case errors.Is(err, selfservice.ErrGrantUsed):
		writeV08Error(w, http.StatusConflict, "grant_used", "grant is already used")
	case errors.Is(err, selfservice.ErrGrantExpired):
		writeV08Error(w, http.StatusConflict, "grant_expired", "grant is expired")
	case errors.Is(err, selfservice.ErrProfileRejected):
		writeV08Error(w, http.StatusConflict, "profile_rejected", "profile creation rejected")
	case errors.Is(err, selfservice.ErrAuthorityUnavailable):
		writeV08Error(w, http.StatusServiceUnavailable, "authority_unavailable", "account authority unavailable")
	default:
		writeV08Error(w, http.StatusInternalServerError, "internal", "self-service unavailable")
	}
}

func (h *selfServiceHandler) limits(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:limit:read", "")
	if !ok {
		return
	}
	view, err := h.service.Limits(r.Context(), account)
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

type profilePayload struct {
	ProfileID string `json:"profile_id"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	OwnerID   string `json:"owner_id"`
}

type createProfileBody struct {
	OperationID          string          `json:"operation_id"`
	ExpectedLimitVersion int64           `json:"expected_limit_version"`
	Profile              json.RawMessage `json:"profile"`
}

func (h *selfServiceHandler) createProfile(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:profile:create", "")
	if !ok {
		return
	}
	var body createProfileBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	if body.OperationID == "" || len(body.Profile) == 0 {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid request")
		return
	}
	var payload profilePayload
	if err := json.Unmarshal(body.Profile, &payload); err != nil {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid profile")
		return
	}
	result, err := h.service.CreateProfile(r.Context(), account, selfservice.CreateProfileInput{
		OperationID: body.OperationID, ExpectedLimitVersion: body.ExpectedLimitVersion,
		ProfileID: payload.ProfileID, OwnerID: payload.OwnerID, Protocol: payload.Protocol,
		ProfileJSON: body.Profile,
	})
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusAccepted, result)
}

func (h *selfServiceHandler) ownRequests(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:request:read", "")
	if !ok {
		return
	}
	cursor, limit, ok := queryLimit(r)
	if !ok {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid cursor or limit")
		return
	}
	requests, err := h.service.OwnRequests(r.Context(), account, r.URL.Query().Get("status"), cursor, limit)
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"requests": requests})
}

type createRequestBody struct {
	OperationID      string          `json:"operation_id"`
	RequestedProfile json.RawMessage `json:"requested_profile"`
	Reason           string          `json:"reason"`
	Device           string          `json:"device"`
}

func (h *selfServiceHandler) createRequest(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:request:create", "")
	if !ok {
		return
	}
	var body createRequestBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	request, created, err := h.service.CreateRequest(r.Context(), account, selfservice.CreateRequestInput{
		OperationID: body.OperationID, RequestedProfileJSON: body.RequestedProfile,
		Reason: body.Reason, Device: body.Device,
	})
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeV08JSON(w, status, request)
}

func (h *selfServiceHandler) ownRequest(w http.ResponseWriter, r *http.Request) {
	account, ok := authorizeV08(w, r, h.auth, "self:request:read", "")
	if !ok {
		return
	}
	request, err := h.service.OwnRequest(r.Context(), account, r.PathValue("request_id"))
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, request)
}

func (h *selfServiceHandler) adminLimit(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "limit:read", r.PathValue("account_id")); !ok {
		return
	}
	view, err := h.service.AdminLimit(r.Context(), r.PathValue("account_id"))
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

type adminLimitBody struct {
	OperationID     string `json:"operation_id"`
	ExpectedVersion int64  `json:"expected_version"`
	Limit           *int64 `json:"limit"`
	Unlimited       bool   `json:"unlimited"`
	Reason          string `json:"reason"`
}

func (h *selfServiceHandler) adminUpdateLimit(w http.ResponseWriter, r *http.Request) {
	account := r.PathValue("account_id")
	var body adminLimitBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "limit:write", account)
	if !ok {
		return
	}
	if !body.Unlimited && body.Limit == nil {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "limit is required")
		return
	}
	limitCount := int64(0)
	if body.Limit != nil {
		limitCount = *body.Limit
	}
	view, err := h.service.AdminUpdateLimit(r.Context(), account, body.OperationID, actor, body.ExpectedVersion, limitCount, body.Unlimited, body.Reason, zeroTime())
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, view)
}

func zeroTime() (t time.Time) { return }

func (h *selfServiceHandler) adminRequests(w http.ResponseWriter, r *http.Request) {
	if _, ok := authorizeV08(w, r, h.auth, "request:read", ""); !ok {
		return
	}
	cursor, limit, ok := queryLimit(r)
	if !ok {
		writeV08Error(w, http.StatusUnprocessableEntity, "validation_failed", "invalid cursor or limit")
		return
	}
	requests, err := h.service.AdminRequests(r.Context(), r.URL.Query().Get("status"), cursor, limit)
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"requests": requests})
}

type decideBody struct {
	OperationID     string `json:"operation_id"`
	ExpectedVersion int64  `json:"expected_version"`
	Decision        string `json:"decision"`
	NewLimit        *int64 `json:"new_limit"`
	Unlimited       bool   `json:"unlimited"`
	Reason          string `json:"reason"`
}

func (h *selfServiceHandler) adminDecide(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("request_id")
	var body decideBody
	if !decodeV08JSON(w, r, &body) {
		return
	}
	actor, ok := authorizeV08(w, r, h.auth, "request:decide", "")
	if !ok {
		return
	}
	newLimit := int64(0)
	if body.NewLimit != nil {
		newLimit = *body.NewLimit
	}
	request, grant, err := h.service.AdminDecideRequest(r.Context(), requestID, selfservice.DecideRequest{
		Decision: body.Decision, NewLimit: newLimit, Unlimited: body.Unlimited,
		Reason: body.Reason, DecidedBy: actor, OperationID: body.OperationID,
		ExpectedVersion: body.ExpectedVersion, Now: zeroTime(),
	})
	if err != nil {
		writeSelfServiceError(w, err)
		return
	}
	writeV08JSON(w, http.StatusOK, map[string]any{"request": request, "grant": grant})
}
