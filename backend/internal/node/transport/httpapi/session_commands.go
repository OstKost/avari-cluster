package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type sessionCommandRequest struct {
	Grant   string               `json:"grant"`
	Command trust.SessionCommand `json:"command"`
	Payload json.RawMessage      `json:"payload"`
}

type createProfilePayload struct {
	Protocol  string `json:"protocol"`
	Name      string `json:"name"`
	Route     string `json:"route"`
	OwnerID   string `json:"owner_id"`
	UserID    string `json:"user_id"`
	ProfileID string `json:"profile_id"`
	ServerID  string `json:"server_id"`
}

type accessPayload struct {
	ProfileID string `json:"profile_id,omitempty"`
	Access    string `json:"access"`
}

type catalogPayload struct {
	Name         string `json:"name"`
	CatalogEpoch int64  `json:"catalog_epoch"`
}

func decodeStrict(raw []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}

// RegisterSessionCommands mounts the Web Admin/Web ЛК/TMA command endpoint
// authenticated by a Node session cookie, CSRF header and authority grant v3.
func RegisterSessionCommands(mux *http.ServeMux, submitter Submitter, auth *AuthService) error {
	if mux == nil || submitter == nil || auth == nil || auth.Accounts == nil {
		return errors.New("submitter and auth service are required")
	}
	mux.HandleFunc("POST /api/v1/session/commands", func(w http.ResponseWriter, r *http.Request) {
		s, _, ok := auth.AuthorizeSession(w, r, true)
		if !ok {
			return
		}
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			writeAuthError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "JSON required")
			return
		}
		var input sessionCommandRequest
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		if input.Grant == "" || len(input.Grant) > 65536 || len(input.Payload) == 0 || len(input.Payload) > 65536 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		if input.Command.ActorID != s.ActorID {
			_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "session_command", Outcome: "Denied", Detail: "actor_mismatch"})
			writeAuthError(w, http.StatusForbidden, "forbidden", "session actor mismatch")
			return
		}
		sum := sha256.Sum256(input.Payload)
		digest := hex.EncodeToString(sum[:])
		if input.Command.PayloadSHA256 != digest {
			_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "session_command", Outcome: "Denied", Detail: "payload_digest_mismatch"})
			writeAuthError(w, http.StatusForbidden, "forbidden", "payload digest mismatch")
			return
		}
		if auth.VerifyGrant != nil {
			if err := auth.VerifyGrant(r.Context(), input.Grant, input.Command, s.Role); err != nil {
				_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "session_command", Outcome: "Denied", Detail: "grant_denied"})
				if errors.Is(err, trust.ErrStale) {
					writeAuthError(w, http.StatusForbidden, "stale_trust", "fresh trust required")
				} else {
					writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
				}
				return
			}
		}
		switch input.Command.Action {
		case "billing:review", "billing:adjust", "billing:configure", "self:billing:pay", "self:billing:snooze":
			dispatchBillingSessionCommand(w, r, auth, s, input.Command.Action, input.Command.OperationID, input.Payload)
			return
		}
		if input.Command.Action == "user:write" {
			handleCatalogSessionCommand(w, r, auth, s.ActorID, input)
			return
		}
		if input.Command.Action == "request:decide" {
			handleRegistrationDecision(w, r, auth, s.ActorID, input)
			return
		}
		if input.Command.Action == "role:assign" {
			handleRoleAssignment(w, r, auth, s.ActorID, input)
			return
		}
		cmd := profiles.Command{OperationID: input.Command.OperationID, ProfileID: input.Command.ProfileID, OwnerID: input.Command.OwnerID, ExpectedVersion: input.Command.ExpectedVersion}
		switch input.Command.Action {
		case "create", "critical:create", "self:profile:create":
			var payload createProfilePayload
			if !decodeStrict(input.Payload, &payload) || payload.Protocol == "" {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid create payload")
				return
			}
			if cmd.ProfileID == "-" {
				if payload.ProfileID == "" {
					writeAuthError(w, http.StatusBadRequest, "invalid_request", "profile_id required")
					return
				}
				cmd.ProfileID = payload.ProfileID
			}
			cmd.Kind = profiles.Create
			cmd.Protocol = payload.Protocol
			cmd.Name = payload.Name
			cmd.Route = payload.Route
			cmd.UserID = payload.UserID
			cmd.ServerID = payload.ServerID
			if input.Command.Action == "self:profile:create" {
				cmd.UserID = s.ActorID
			}
		case "revoke", "critical:revoke":
			cmd.Kind = profiles.Revoke
		case "rotate", "critical:rotate":
			cmd.Kind = profiles.Rotate
		case "block", "unblock":
			var payload accessPayload
			wantAccess := "blocked"
			if input.Command.Action == "unblock" {
				wantAccess = "active"
			}
			if !decodeStrict(input.Payload, &payload) || payload.Access != wantAccess || payload.ProfileID != "" && payload.ProfileID != cmd.ProfileID {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid block/unblock payload")
				return
			}
			if input.Command.Action == "block" {
				cmd.Kind = profiles.Block
			} else {
				cmd.Kind = profiles.Unblock
			}
		default:
			switch input.Command.Action {
			case "membership:write", "trust:checkpoint", "grant:issue", "grant:revoke",
				"node:write", "cascade:write", "limit:write":
				writeAuthError(w, http.StatusBadRequest, "unsupported_action", "domain mutation is not available in this release backend")
			default:
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "unsupported session action")
			}
			return
		}
		commandJSON, err := json.Marshal(input.Command)
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "command unavailable")
			return
		}
		envelope, err := json.Marshal([]string{input.Grant, string(commandJSON), string(input.Payload)})
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "command unavailable")
			return
		}
		_, err = submitter.Submit(r.Context(), cmd, envelope)
		if err != nil {
			switch {
			case errors.Is(err, trust.ErrStale):
				writeAuthError(w, http.StatusForbidden, "stale_trust", "fresh trust required")
			case errors.Is(err, profiles.ErrInvalid):
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			case errors.Is(err, commands.ErrAuthorization):
				writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
			case errors.Is(err, profiles.ErrOperationIDReuse), errors.Is(err, profiles.ErrEnvelopeMismatch):
				writeAuthError(w, http.StatusConflict, "conflict", "operation ID conflict")
			default:
				writeAuthError(w, http.StatusInternalServerError, "unavailable", "operation unavailable")
			}
			return
		}
		w.Header().Set("Location", "/api/v1/operations/"+cmd.OperationID)
		writeAuthJSON(w, http.StatusAccepted, map[string]string{"operation_id": cmd.OperationID, "status": "AcceptedLocally"})
	})
	return nil
}

func handleCatalogSessionCommand(w http.ResponseWriter, r *http.Request, auth *AuthService, actorID string, input sessionCommandRequest) {
	if auth.Catalog == nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "catalog unavailable")
		return
	}
	var payload catalogPayload
	if !decodeStrict(input.Payload, &payload) {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid catalog payload")
		return
	}
	_, epoch, err := auth.Catalog.Current(r.Context())
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "catalog unavailable")
		return
	}
	if payload.CatalogEpoch != 0 && payload.CatalogEpoch != epoch {
		writeAuthError(w, http.StatusConflict, "conflict", "catalog epoch conflict")
		return
	}
	action := "delete"
	id := input.Command.ProfileID
	if id == "-" || id == "" {
		action = "create"
		id = ""
	} else if payload.Name != "" {
		action = "rename"
	}
	user, err := auth.Catalog.SessionApply(r.Context(), epoch, input.Command.OperationID, action, id, payload.Name, int64(input.Command.ExpectedVersion))
	if err != nil {
		switch {
		case errors.Is(err, catalog.ErrConflict):
			writeAuthError(w, http.StatusConflict, "conflict", "operation ID or version conflict")
		case errors.Is(err, catalog.ErrInvalid):
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		case errors.Is(err, catalog.ErrEpoch):
			writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "catalog unavailable")
		default:
			writeAuthError(w, http.StatusInternalServerError, "unavailable", "catalog unavailable")
		}
		return
	}
	_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: actorID, Action: "catalog_" + action, Outcome: "AcceptedLocally"})
	w.Header().Set("Location", "/api/v1/operations/"+input.Command.OperationID+"?kind=catalog")
	writeAuthJSON(w, http.StatusAccepted, map[string]any{"operation_id": input.Command.OperationID, "status": "AcceptedLocally", "user_result": map[string]any{"user_id": user.ID, "version": user.Version}})
}

type registrationDecisionPayload struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Role     string `json:"role"`
}

func handleRegistrationDecision(w http.ResponseWriter, r *http.Request, auth *AuthService, adminActor string, input sessionCommandRequest) {
	var payload registrationDecisionPayload
	if !decodeStrict(input.Payload, &payload) {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration decision payload")
		return
	}
	payload.Reason = strings.TrimSpace(payload.Reason)
	if len(payload.Reason) > 512 || (payload.Decision != "approve" && payload.Decision != "reject") || (payload.Decision == "reject" && payload.Reason == "") {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration decision payload")
		return
	}
	requestID := input.Command.ProfileID
	if requestID == "" || requestID == "-" {
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "registration request id required")
		return
	}
	_, err := auth.decideRegistration(r.Context(), adminActor, requestID, payload.Decision, payload.Reason, payload.Role)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalid):
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid registration decision payload")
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
	w.Header().Set("Location", "/api/v1/requests")
	writeAuthJSON(w, http.StatusAccepted, map[string]string{"operation_id": input.Command.OperationID, "status": "Applied"})
}
