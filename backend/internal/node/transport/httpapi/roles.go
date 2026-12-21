package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
)

type roleAccountView struct {
	ActorID        string `json:"actor_id"`
	Login          string `json:"login"`
	Name           string `json:"name,omitempty"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	Version        int64  `json:"version"`
	SelfRegistered bool   `json:"self_registered"`
}

func (a *AuthService) listRoleAccounts(ctx context.Context) ([]roleAccountView, error) {
	if a.Accounts == nil {
		return []roleAccountView{}, nil
	}
	list, err := a.Accounts.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]roleAccountView, 0, len(list))
	for _, acc := range list {
		name := acc.DisplayName
		if name == "" {
			name = acc.Login
		}
		status := acc.Status
		if status == "" {
			status = accounts.StatusActive
		}
		out = append(out, roleAccountView{
			ActorID: acc.ActorID, Login: acc.Login, Name: name, Role: acc.Role,
			Status: status, Version: acc.RoleVersion, SelfRegistered: acc.SelfRegistered,
		})
	}
	return out, nil
}

type roleAssignPayload struct {
	Role            string  `json:"role"`
	ExpectedVersion *uint64 `json:"expected_version,omitempty"`
}

func handleRoleAssignment(w http.ResponseWriter, r *http.Request, auth *AuthService, adminActor string, input sessionCommandRequest) {
	var payload roleAssignPayload
	if !decodeStrict(input.Payload, &payload) {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid role assignment payload")
		return
	}
	role := strings.TrimSpace(payload.Role)
	if role != "user" && role != "web-admin" {
		writeAuthError(w, http.StatusBadRequest, "invalid_role", "role is not assignable in this release")
		return
	}
	expected := input.Command.ExpectedVersion
	if payload.ExpectedVersion != nil {
		if expected != 0 && expected != *payload.ExpectedVersion {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "expected_version mismatch")
			return
		}
		expected = *payload.ExpectedVersion
	}
	if expected == 0 {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "expected_version required")
		return
	}
	targetID := input.Command.ProfileID
	if targetID == "" || targetID == "-" {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "target account required")
		return
	}
	acc, err := auth.Accounts.FindByActor(r.Context(), targetID)
	if errors.Is(err, accounts.ErrNotFound) {
		writeAuthError(w, http.StatusNotFound, "not_found", "account not found")
		return
	}
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "account store unavailable")
		return
	}
	if acc.Status != accounts.StatusActive {
		writeAuthError(w, http.StatusConflict, "account_not_active", "account is not active")
		return
	}
	if targetID == adminActor && role != acc.Role {
		writeAuthError(w, http.StatusForbidden, "self_role_change_forbidden", "cannot change own role")
		return
	}
	updated, err := auth.Accounts.SetRole(r.Context(), targetID, role, expected)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalidRole):
			writeAuthError(w, http.StatusBadRequest, "invalid_role", "role is not assignable in this release")
		case errors.Is(err, accounts.ErrVersionConflict):
			writeAuthError(w, http.StatusConflict, "conflict", "role version conflict")
		case errors.Is(err, accounts.ErrLastAdmin):
			writeAuthError(w, http.StatusConflict, "last_web_admin", "cannot remove last active web-admin")
		case errors.Is(err, accounts.ErrInactive):
			writeAuthError(w, http.StatusConflict, "account_not_active", "account is not active")
		case errors.Is(err, accounts.ErrNotFound):
			writeAuthError(w, http.StatusNotFound, "not_found", "account not found")
		default:
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "role assignment unavailable")
		}
		return
	}
	if acc.Role != updated.Role {
		if err := auth.Sessions.RevokeActor(r.Context(), targetID); err != nil {
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "session revocation unavailable")
			return
		}
	}
	_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{
		ActorID: adminActor, Action: "role_assign", Outcome: "Allowed",
		Detail: "target=" + targetID + " role=" + updated.Role + " version=" + strconv.FormatInt(updated.RoleVersion, 10),
	})
	w.Header().Set("Location", "/api/v1/roles")
	writeAuthJSON(w, http.StatusAccepted, map[string]any{
		"operation_id": input.Command.OperationID,
		"status":       "Applied",
		"role":         updated.Role,
		"version":      updated.RoleVersion,
	})
}
