package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type operatorRegistrationDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Actor    string `json:"actor"`
}

// RegisterOperatorRegistrations mounts operator mTLS endpoints for listing and
// deciding self-registration requests. Calls must additionally prove operator
// mTLS via operatorAllowed; sessions are not accepted on this route even
// though the outer HTTPS server also admits session cookies. Decisions reuse
// the same registration domain logic as Web Admin, require fresh trust and
// bind the actor into the account decision and audit trail.
func RegisterOperatorRegistrations(mux *http.ServeMux, auth *AuthService, requireFresh func(context.Context) error, operatorAllowed func(*http.Request) bool) error {
	if mux == nil || auth == nil || auth.Accounts == nil || requireFresh == nil || operatorAllowed == nil {
		return errors.New("operator registration dependencies are required")
	}
	requireOperator := func(w http.ResponseWriter, r *http.Request) bool {
		if !operatorAllowed(r) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "operator mTLS required")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /admin/v1/registrations", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		requests, err := auth.listRegistrationRequests(r.Context())
		if err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "registrations unavailable")
			return
		}
		writeAuthJSON(w, http.StatusOK, map[string]any{"requests": requests})
	})
	mux.HandleFunc("POST /admin/v1/registrations/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		var input operatorRegistrationDecision
		if !decodeAuthJSON(w, r, &input) {
			return
		}
		requestID := r.PathValue("id")
		if requestID == "" || len(requestID) > 128 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "registration request id required")
			return
		}
		input.Reason = strings.TrimSpace(input.Reason)
		input.Actor = strings.TrimSpace(input.Actor)
		if input.Actor == "" {
			input.Actor = "operator"
		}
		if len(input.Reason) > 512 ||
			(input.Decision != "approve" && input.Decision != "reject") ||
			(input.Decision == "reject" && input.Reason == "") ||
			!validOperatorActor(input.Actor) {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration decision")
			return
		}
		if err := requireFresh(r.Context()); err != nil {
			if errors.Is(err, trust.ErrStale) {
				writeAuthError(w, http.StatusForbidden, "stale_trust", "fresh trust required")
			} else {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "trust freshness unavailable")
			}
			return
		}
		updated, err := auth.decideRegistration(r.Context(), input.Actor, requestID, input.Decision, input.Reason, "")
		if err != nil {
			switch {
			case errors.Is(err, accounts.ErrInvalid):
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration decision")
			case errors.Is(err, accounts.ErrNotFound):
				writeAuthError(w, http.StatusNotFound, "not_found", "registration request not found")
			case errors.Is(err, errRegistrationConflict):
				writeAuthError(w, http.StatusConflict, "conflict", "registration request already decided")
			case errors.Is(err, errRegistrationIssuer):
				writeAuthError(w, http.StatusServiceUnavailable, "registration_unavailable", "registration grant issuer unavailable")
			default:
				writeAuthError(w, http.StatusInternalServerError, "unavailable", "registration decision unavailable")
			}
			return
		}
		writeAuthJSON(w, http.StatusOK, map[string]any{"request": registrationView(updated)})
	})
	return nil
}

func validOperatorActor(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '_' || ch == '-' || ch == ':' || ch == '@' {
			continue
		}
		return false
	}
	return true
}
