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

	"github.com/OstKost/avari-cluster/backend/internal/node/admin"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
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

func isAdminDomainAction(action string) bool {
	switch action {
	case "membership:write", "trust:checkpoint", "grant:issue", "grant:revoke",
		"node:write", "cascade:write", "limit:write":
		return true
	}
	return false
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
		if auth.Admin != nil {
			if revoked, err := auth.Admin.MembershipRevoked(r.Context(), s.ActorID); err != nil {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "membership unavailable")
				return
			} else if revoked {
				_ = auth.Accounts.RecordAudit(r.Context(), accounts.AuditEvent{ActorID: s.ActorID, Action: "session_command", Outcome: "Denied", Detail: "membership_revoked"})
				writeAuthError(w, http.StatusForbidden, "forbidden", "membership revoked")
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
		if isAdminDomainAction(input.Command.Action) {
			handleAdminSessionCommand(w, r, auth, s.ActorID, s.Role, input, digest)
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
			protocol, ok := protocols.Canonical(payload.Protocol)
			if !ok {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "unsupported profile protocol")
				return
			}
			payload.Protocol = protocol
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
			if !enforceProfileLimit(w, r, auth, s.ActorID, s.Role, cmd.OperationID, cmd.UserID) {
				return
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
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "unsupported session action")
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

func enforceProfileLimit(w http.ResponseWriter, r *http.Request, auth *AuthService, actorID, actorRole, operationID, userID string) bool {
	if auth.Admin == nil || auth.Profiles == nil {
		return true
	}
	target := userID
	if target == "" {
		target = actorID
	}
	role := actorRole
	if target != actorID && auth.Accounts != nil {
		if acc, err := auth.Accounts.FindByActor(r.Context(), target); err == nil {
			role = acc.Role
		}
	}
	limit, found, err := auth.Admin.FlexibleProfileLimit(r.Context(), target, role)
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "limits unavailable")
		return false
	}
	if !found {
		return true
	}
	views, err := auth.Profiles.ListProfileViewsForUser(r.Context(), target)
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "profiles unavailable")
		return false
	}
	used := int64(0)
	for _, v := range views {
		if !v.Revoked && v.Status != "Revoked" {
			used++
		}
	}
	if used >= limit {
		_ = auth.Admin.RecordAudit(r.Context(), operationID, actorID, "limit:enforce", target, "Denied", "profile limit exceeded")
		writeAuthError(w, http.StatusConflict, "limit_exceeded", "profile limit exceeded")
		return false
	}
	return true
}

func handleAdminSessionCommand(w http.ResponseWriter, r *http.Request, auth *AuthService, actorID, actorRole string, input sessionCommandRequest, digest string) {
	store := auth.Admin
	if store == nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "admin domain unavailable")
		return
	}
	cmd := input.Command
	ctx := r.Context()
	action := cmd.Action
	create := func(target string, payload []byte) (admin.Operation, bool, bool) {
		op, created, err := store.CreateOperation(ctx, admin.OperationInput{
			OperationID: cmd.OperationID, Action: action, ActorID: actorID, GrantID: cmd.GrantID,
			OwnerID: cmd.OwnerID, TargetID: target, ExpectedVersion: cmd.ExpectedVersion,
			PayloadDigest: digest, Payload: payload,
		})
		if err != nil {
			mapAdminError(w, err)
			return op, false, false
		}
		if !created {
			respondExistingAdminOperation(w, op)
			return op, false, false
		}
		return op, true, true
	}
	switch action {
	case "membership:write":
		in, err := admin.DecodeMembershipPayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid membership payload")
			return
		}
		if err := store.ValidateMembershipInput(in, actorID, cmd.ExpectedVersion, store.Now()); err != nil {
			mapAdminError(w, err)
			return
		}
		op, created, proceed := create(in.Subject, input.Payload)
		if !proceed {
			return
		}
		err = store.HandleMembershipWrite(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "node:write":
		in, err := admin.DecodeNodePayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid node payload")
			return
		}
		target := cmd.ProfileID
		if target == "-" || target == "" {
			target = in.ID
		}
		if target != in.ID {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "node target mismatch")
			return
		}
		if err := store.ValidateNodeInput(in, admin.Operation{TargetID: target}); err != nil {
			mapAdminError(w, err)
			return
		}
		op, created, proceed := create(target, input.Payload)
		if !proceed {
			return
		}
		err = store.HandleNodeWrite(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "grant:issue":
		in, err := admin.DecodeGrantIssuePayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid grant payload")
			return
		}
		grantID, err := store.PrepareGrantIssue(cmd.OperationID, actorID, cmd.OwnerID, cmd.ExpectedVersion, &in)
		if err != nil {
			mapAdminError(w, err)
			return
		}
		stored, _ := json.Marshal(in)
		op, created, proceed := create(grantID, stored)
		if !proceed {
			return
		}
		err = store.HandleGrantIssue(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "grant:revoke":
		in, err := admin.DecodeGrantRevokePayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid grant revoke payload")
			return
		}
		if !admin.ValidID(in.GrantID) {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid grant_id")
			return
		}
		op, created, proceed := create(in.GrantID, input.Payload)
		if !proceed {
			return
		}
		err = store.HandleGrantRevoke(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "cascade:write":
		in, err := admin.DecodeCascadePayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid cascade payload")
			return
		}
		if !admin.ValidID(cmd.ProfileID) || cmd.ProfileID == "-" {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "cascade_id required")
			return
		}
		op, created, proceed := create(cmd.ProfileID, input.Payload)
		if !proceed {
			return
		}
		err = store.HandleCascadeWrite(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "limit:write":
		in, err := admin.DecodeLimitPayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid limit payload")
			return
		}
		target, err := store.LimitTarget(in)
		if err != nil {
			mapAdminError(w, err)
			return
		}
		op, created, proceed := create(target, input.Payload)
		if !proceed {
			return
		}
		err = store.HandleLimitWrite(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	case "trust:checkpoint":
		in, err := admin.DecodeCheckpointPayload(input.Payload)
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid checkpoint payload")
			return
		}
		op, created, proceed := create("trust-checkpoint", input.Payload)
		if !proceed {
			return
		}
		err = store.HandleCheckpoint(ctx, op, in)
		finishAdminMutation(w, r, store, op, created, err)
	default:
		_ = actorRole
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "unsupported session action")
	}
}

func respondExistingAdminOperation(w http.ResponseWriter, op admin.Operation) {
	if op.Status == admin.StatusConflict {
		writeAuthError(w, http.StatusConflict, "conflict", "operation conflict")
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+op.OperationID)
	writeAuthJSON(w, http.StatusAccepted, map[string]string{"operation_id": op.OperationID, "status": "AcceptedLocally"})
}

func finishAdminMutation(w http.ResponseWriter, r *http.Request, store *admin.Store, op admin.Operation, created bool, err error) {
	if err != nil {
		ctx := r.Context()
		if errors.Is(err, admin.ErrInvalid) || errors.Is(err, admin.ErrForbidden) {
			_ = store.RecordAudit(ctx, op.OperationID, op.ActorID, op.Action, op.TargetID, "Denied", err.Error())
			if created {
				_ = store.DiscardOperation(ctx, op.OperationID)
			}
			mapAdminError(w, err)
			return
		}
		if errors.Is(err, admin.ErrConflict) && created {
			_ = store.FailOperation(ctx, op.OperationID, admin.StatusConflict, err.Error())
		}
		if errors.Is(err, admin.ErrNotFound) && created {
			_ = store.DiscardOperation(ctx, op.OperationID)
		}
		mapAdminError(w, err)
		return
	}
	location := "/api/v1/operations/" + op.OperationID
	w.Header().Set("Location", location)
	writeAuthJSON(w, http.StatusAccepted, map[string]string{"operation_id": op.OperationID, "status": "AcceptedLocally"})
}

func mapAdminError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, admin.ErrInvalid):
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, admin.ErrForbidden), errors.Is(err, trust.ErrUnauthorized):
		writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
	case errors.Is(err, admin.ErrNotFound):
		writeAuthError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, admin.ErrConflict):
		writeAuthError(w, http.StatusConflict, "conflict", "conflict")
	case errors.Is(err, admin.ErrLimitExceeded):
		writeAuthError(w, http.StatusConflict, "limit_exceeded", "limit exceeded")
	case errors.Is(err, admin.ErrUnavailable):
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "domain unavailable")
	case errors.Is(err, trust.ErrStale):
		writeAuthError(w, http.StatusConflict, "conflict", "stale checkpoint")
	default:
		writeAuthError(w, http.StatusInternalServerError, "unavailable", "domain unavailable")
	}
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
