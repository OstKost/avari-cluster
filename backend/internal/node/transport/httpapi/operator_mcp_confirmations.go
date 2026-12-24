package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	mcpaccess "github.com/OstKost/avari-cluster/backend/internal/node/mcp"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// OperatorMCPOptions wires export execution into operator MCP confirmations.
// When ExportGate or Artifacts is unset, approved export actions fail safely
// with status=failed and no artifact.
type OperatorMCPOptions struct {
	ExportGate exporter
	Artifacts  *mcpaccess.ExportArtifactStore
	Profiles   ExportEligibilityStore
}

type operatorMCPDecision struct {
	Decision       string `json:"decision"`
	TelegramUserID int64  `json:"telegram_user_id"`
}

type storedCreateProfileParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	ProfileID   string `json:"profile_id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	Route       string `json:"route"`
	ServerID    string `json:"server_id,omitempty"`
}

type storedRequestDecisionParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	RequestID   string `json:"request_id"`
	Decision    string `json:"decision"`
	Reason      string `json:"reason,omitempty"`
}

type storedExportProfileParams struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	ProfileID   string `json:"profile_id"`
}

// RegisterOperatorMCPConfirmations mounts the internal operator mTLS
// endpoints used by avari-bot to poll pending MCP write confirmations and
// return the bound Telegram user's decision. Sessions are not accepted here
// even though the outer HTTPS server admits session cookies.
func RegisterOperatorMCPConfirmations(mux *http.ServeMux, auth *AuthService, requireFresh func(context.Context) error, operatorAllowed func(*http.Request) bool) error {
	return RegisterOperatorMCPConfirmationsWithOptions(mux, auth, requireFresh, operatorAllowed, OperatorMCPOptions{})
}

// RegisterOperatorMCPConfirmationsWithOptions is RegisterOperatorMCPConfirmations
// with export execution dependencies (runtime export gate and process-local
// one-time artifact store shared with MCP resources).
func RegisterOperatorMCPConfirmationsWithOptions(mux *http.ServeMux, auth *AuthService, requireFresh func(context.Context) error, operatorAllowed func(*http.Request) bool, opts OperatorMCPOptions) error {
	if mux == nil || auth == nil || auth.Accounts == nil || requireFresh == nil || operatorAllowed == nil {
		return errors.New("operator mcp confirmation dependencies are required")
	}
	requireOperator := func(w http.ResponseWriter, r *http.Request) bool {
		if !operatorAllowed(r) {
			writeAuthError(w, http.StatusForbidden, "forbidden", "operator mTLS required")
			return false
		}
		return true
	}
	mux.HandleFunc("GET /admin/v1/mcp/confirmations/pending", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		list, err := auth.Accounts.ListMCPPendingConfirmations(r.Context(), auth.now(), 50)
		if err != nil {
			if errors.Is(err, accounts.ErrInvalid) {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			} else {
				writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "confirmations unavailable")
			}
			return
		}
		views := make([]map[string]any, 0, len(list))
		for _, item := range list {
			views = append(views, map[string]any{
				"id": item.ID, "telegram_user_id": item.TelegramUserID,
				"tool": item.Tool, "summary": item.Summary,
				"expires_at": time.Unix(item.ExpiresAt, 0).UTC().Format(time.RFC3339),
				"created_at": time.Unix(item.CreatedAt, 0).UTC().Format(time.RFC3339),
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"confirmations": views})
	})
	mux.HandleFunc("POST /admin/v1/mcp/confirmations/{id}/notified", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		actionID := r.PathValue("id")
		if err := auth.Accounts.MarkMCPPendingNotified(r.Context(), actionID, auth.now()); err != nil {
			writeMCPActionHTTPError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /admin/v1/mcp/confirmations/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		if !requireOperator(w, r) {
			return
		}
		actionID := r.PathValue("id")
		if actionID == "" || len(actionID) > 128 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid confirmation id")
			return
		}
		var input operatorMCPDecision
		if !decodeRequest(w, r, &input) {
			return
		}
		input.Decision = strings.TrimSpace(input.Decision)
		if (input.Decision != "approve" && input.Decision != "reject") || input.TelegramUserID <= 0 {
			writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid confirmation decision")
			return
		}
		action, err := auth.Accounts.DecideMCPPendingAction(r.Context(), actionID, input.Decision, input.TelegramUserID, auth.now())
		if err != nil {
			writeMCPActionHTTPError(w, err)
			return
		}
		switch action.Status {
		case accounts.MCPPendingStatusRejected, accounts.MCPPendingStatusApplied,
			accounts.MCPPendingStatusAccepted, accounts.MCPPendingStatusFailed:
			writeJSON(w, http.StatusOK, pendingActionResponse(action))
			return
		case accounts.MCPPendingStatusExecuting:
			switch action.Tool {
			case "prepare_create_profile":
				executeMCPCreateProfile(w, r, auth, action)
			case "prepare_approve_request", "prepare_reject_request":
				executeMCPRequestDecision(w, r, auth, action, requireFresh)
			case "prepare_export_profile":
				executeMCPExportProfile(w, r, auth, action, opts)
			default:
				finishMCPActionFailure(w, r, auth, action, "failed", "unavailable", http.StatusServiceUnavailable, "unavailable", "action unavailable")
			}
			return
		default:
			writeAuthError(w, http.StatusConflict, "conflict", "confirmation conflict")
		}
	})
	return nil
}

func pendingActionResponse(action accounts.MCPPendingAction) map[string]any {
	out := map[string]any{
		"action_id": action.ID, "operation_id": action.OperationID, "status": action.Status,
	}
	if strings.TrimSpace(action.ResultJSON) != "" && json.Valid([]byte(action.ResultJSON)) {
		out["result"] = json.RawMessage(action.ResultJSON)
	}
	return out
}

func writeMCPActionHTTPError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrMCPActionInvalidDecision), errors.Is(err, accounts.ErrInvalid):
		writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, accounts.ErrMCPActionNotFound):
		writeAuthError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, accounts.ErrMCPActionForbidden):
		writeAuthError(w, http.StatusForbidden, "forbidden", "forbidden")
	case errors.Is(err, accounts.ErrMCPActionExpired):
		writeAuthError(w, http.StatusGone, "expired", "confirmation expired")
	case errors.Is(err, accounts.ErrMCPActionConflict):
		writeAuthError(w, http.StatusConflict, "conflict", "confirmation conflict")
	default:
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "confirmation unavailable")
	}
}

func finishMCPActionFailure(w http.ResponseWriter, r *http.Request, auth *AuthService, action accounts.MCPPendingAction, status, reason string, httpStatus int, code, message string) {
	result, _ := json.Marshal(map[string]any{
		"operation_id": action.OperationID, "status": "Failed", "tool": action.Tool, "reason": reason,
	})
	if updated, err := auth.Accounts.FinishMCPPendingAction(r.Context(), action.ID, status, result, auth.now()); err == nil {
		_ = updated
	}
	writeAuthError(w, httpStatus, code, message)
}

func recheckMCPActionActor(ctx context.Context, auth *AuthService, action accounts.MCPPendingAction, role, actionName, scope string, now time.Time) (accounts.Account, accounts.MCPToken, error) {
	if auth == nil || auth.Accounts == nil {
		return accounts.Account{}, accounts.MCPToken{}, errors.New("auth unavailable")
	}
	token, err := auth.Accounts.CheckMCPTokenActive(ctx, action.ActorID, action.TokenID, now)
	if err != nil {
		return accounts.Account{}, accounts.MCPToken{}, err
	}
	acc, err := auth.Accounts.FindByActor(ctx, action.ActorID)
	if err != nil {
		return accounts.Account{}, accounts.MCPToken{}, err
	}
	if acc.Status != accounts.StatusActive || acc.TelegramUserID <= 0 || acc.Role != role ||
		!trust.RoleAllows(acc.Role, actionName) || !mcpaccess.HasScope(token.Scopes, scope) {
		return accounts.Account{}, accounts.MCPToken{}, errors.New("actor no longer permitted")
	}
	return acc, token, nil
}

func executeMCPCreateProfile(w http.ResponseWriter, r *http.Request, auth *AuthService, action accounts.MCPPendingAction) {
	ctx := r.Context()
	now := auth.now()
	acc, _, err := recheckMCPActionActor(ctx, auth, action, "user", "self:profile:create", mcpaccess.ScopeProfilesWrite, now)
	if err != nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var params storedCreateProfileParams
	if err := json.Unmarshal([]byte(action.ParamsJSON), &params); err != nil ||
		params.OperationID != action.OperationID || params.Tool != "prepare_create_profile" ||
		!validProfileID(params.ProfileID) || params.Name == "" || params.Protocol == "" ||
		(params.Route != "Direct" && params.Route != "Double Hop") {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", "invalid prepared action")
		return
	}
	if params.ServerID != "" {
		var registry NodeRegistry
		if auth.Registry != nil {
			registry = auth.Registry
		}
		if err := ValidateServerSelection(ctx, auth.NodeID, auth.Admin, registry, params.ServerID, now); err != nil {
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	payload, err := json.Marshal(commands.ProfilePayload{
		Protocol: params.Protocol, Name: params.Name, Route: params.Route,
		OwnerID: auth.NodeID, ProfileID: params.ProfileID, ServerID: params.ServerID,
	})
	if err != nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "operation unavailable")
		return
	}
	if auth.NodeID == "" || auth.ClusterID == "" || auth.Submitter == nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "operation unavailable")
		return
	}
	base := profiles.Command{OperationID: action.OperationID, ProfileID: params.ProfileID, OwnerID: auth.NodeID, ExpectedVersion: 0}
	cmd, err := commands.BuildProfileCommand("self:profile:create", payload, base, action.ActorID)
	if err != nil || cmd.Validate() != nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", "invalid prepared action")
		return
	}
	if err := checkProfileLimit(ctx, auth, action.ActorID, acc.Role, action.OperationID, action.ActorID); err != nil {
		if errors.Is(err, errProfileLimitExceeded) {
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "limit_exceeded", http.StatusConflict, "limit_exceeded", "profile limit exceeded")
		} else {
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "limits unavailable")
		}
		return
	}
	sum := sha256.Sum256(payload)
	sc := trust.SessionCommand{
		V: "avari-session-command-v1", Cluster: auth.ClusterID, OperationID: action.OperationID,
		ActorID: action.ActorID, Role: acc.Role, Action: "self:profile:create",
		OwnerID: auth.NodeID, ProfileID: params.ProfileID, ExpectedVersion: 0,
		PayloadSHA256: hex.EncodeToString(sum[:]),
	}
	commandJSON, err := json.Marshal(sc)
	if err != nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "operation unavailable")
		return
	}
	envelope, err := json.Marshal([]string{"role:" + acc.Role, string(commandJSON), string(payload)})
	if err != nil || len(envelope) > 65536 {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "operation unavailable")
		return
	}
	if _, err := auth.Submitter.Submit(ctx, cmd, envelope); err != nil {
		switch {
		case errors.Is(err, trust.ErrStale):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "stale_trust", http.StatusForbidden, "stale_trust", "fresh trust required")
		case errors.Is(err, profiles.ErrInvalid):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", "invalid request")
		case errors.Is(err, commands.ErrAuthorization):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		case errors.Is(err, profiles.ErrOperationIDReuse), errors.Is(err, profiles.ErrEnvelopeMismatch):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "conflict", http.StatusConflict, "conflict", "operation conflict")
		default:
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "operation unavailable")
		}
		return
	}
	result, _ := json.Marshal(map[string]any{
		"operation_id": action.OperationID, "status": "AcceptedLocally", "tool": action.Tool, "profile_id": params.ProfileID,
	})
	updated, err := auth.Accounts.FinishMCPPendingAction(ctx, action.ID, accounts.MCPPendingStatusAccepted, result, now)
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "confirmation unavailable")
		return
	}
	writeJSON(w, http.StatusOK, pendingActionResponse(updated))
}

func executeMCPRequestDecision(w http.ResponseWriter, r *http.Request, auth *AuthService, action accounts.MCPPendingAction, requireFresh func(context.Context) error) {
	ctx := r.Context()
	now := auth.now()
	_, _, err := recheckMCPActionActor(ctx, auth, action, "admin", "request:decide", mcpaccess.ScopeRequestsDecide, now)
	if err != nil {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var params storedRequestDecisionParams
	if err := json.Unmarshal([]byte(action.ParamsJSON), &params); err != nil ||
		params.OperationID != action.OperationID || params.RequestID != action.TargetID ||
		(params.Decision != "approve" && params.Decision != "reject") ||
		(params.Decision == "reject" && strings.TrimSpace(params.Reason) == "") {
		finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", "invalid prepared action")
		return
	}
	if err := requireFresh(ctx); err != nil {
		if errors.Is(err, trust.ErrStale) {
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "stale_trust", http.StatusForbidden, "stale_trust", "fresh trust required")
		} else {
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "trust freshness unavailable")
		}
		return
	}
	view, err := auth.decideAnyRequest(ctx, action.ActorID, params.RequestID, params.Decision, params.Reason, "")
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalid):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "invalid_request", http.StatusBadRequest, "invalid_request", "invalid request")
		case errors.Is(err, accounts.ErrNotFound):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "not_found", http.StatusNotFound, "not_found", "request not found")
		case errors.Is(err, errRegistrationConflict):
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "conflict", http.StatusConflict, "conflict", "request already decided")
		default:
			finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, "unavailable", http.StatusServiceUnavailable, "unavailable", "request decision unavailable")
		}
		return
	}
	result, _ := json.Marshal(map[string]any{
		"operation_id": action.OperationID, "status": "Applied", "tool": action.Tool,
		"request_id": view.ID, "decision": params.Decision, "request_status": view.Status,
	})
	updated, err := auth.Accounts.FinishMCPPendingAction(ctx, action.ID, accounts.MCPPendingStatusApplied, result, now)
	if err != nil {
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "confirmation unavailable")
		return
	}
	writeJSON(w, http.StatusOK, pendingActionResponse(updated))
}

func zeroExportBytes(data []byte) {
	for i := range data {
		data[i] = 0
	}
}

func auditMCPExportArtifact(ctx context.Context, auth *AuthService, action accounts.MCPPendingAction, outcome, detail string) {
	if auth == nil || auth.Accounts == nil {
		return
	}
	if len(detail) > 512 {
		detail = detail[:512]
	}
	_ = auth.Accounts.RecordAudit(ctx, accounts.AuditEvent{
		ActorID: action.ActorID, Action: "mcp_export_artifact", Outcome: outcome, Detail: detail,
	})
}

func failMCPExport(w http.ResponseWriter, r *http.Request, auth *AuthService, action accounts.MCPPendingAction, profileID, outcome, reason string, httpStatus int, code, message string) {
	detail := "action_id=" + action.ID + " reason=" + reason + " outcome=" + outcome
	if profileID != "" {
		detail = "action_id=" + action.ID + " profile_id=" + profileID + " reason=" + reason + " outcome=" + outcome
	}
	auditMCPExportArtifact(r.Context(), auth, action, outcome, detail)
	finishMCPActionFailure(w, r, auth, action, accounts.MCPPendingStatusFailed, reason, httpStatus, code, message)
}

func executeMCPExportProfile(w http.ResponseWriter, r *http.Request, auth *AuthService, action accounts.MCPPendingAction, opts OperatorMCPOptions) {
	ctx := r.Context()
	now := auth.now()
	if _, _, err := recheckMCPActionActor(ctx, auth, action, "user", "self:profile:export", mcpaccess.ScopeProfilesExport, now); err != nil {
		failMCPExport(w, r, auth, action, "", "Denied", "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var params storedExportProfileParams
	if err := json.Unmarshal([]byte(action.ParamsJSON), &params); err != nil ||
		params.OperationID != action.OperationID || params.Tool != "prepare_export_profile" ||
		params.ProfileID != action.TargetID || !validProfileID(params.ProfileID) {
		failMCPExport(w, r, auth, action, "", "Denied", "invalid_request", http.StatusBadRequest, "invalid_request", "invalid prepared action")
		return
	}
	var store ExportEligibilityStore
	if opts.Profiles != nil {
		store = opts.Profiles
	} else if auth.Store != nil {
		store = auth.Store
	}
	if store == nil || opts.ExportGate == nil || opts.Artifacts == nil {
		failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		return
	}
	profile, err := ResolveExportableProfile(ctx, store, auth.NodeID, action.ActorID, params.ProfileID)
	if err != nil {
		switch {
		case errors.Is(err, ErrExportProfileNotFound):
			failMCPExport(w, r, auth, action, params.ProfileID, "Denied", "not_found", http.StatusNotFound, "not_found", "not_found")
		case errors.Is(err, ErrExportProfileNotEligible):
			failMCPExport(w, r, auth, action, params.ProfileID, "Denied", "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		default:
			failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		}
		return
	}
	config, err := opts.ExportGate.Export(ctx, profile)
	if err != nil || len(config) == 0 || len(config) > maxExportConfigBytes {
		zeroExportBytes(config)
		failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		return
	}
	// Re-check active eligibility after the runtime read, mirroring the Owner
	// export endpoint; a profile changed or revoked mid-export never yields an
	// artifact.
	if _, err := ResolveExportableProfile(ctx, store, auth.NodeID, action.ActorID, params.ProfileID); err != nil {
		zeroExportBytes(config)
		if errors.Is(err, ErrExportProfileNotEligible) || errors.Is(err, ErrExportProfileNotFound) {
			failMCPExport(w, r, auth, action, params.ProfileID, "Denied", "forbidden", http.StatusForbidden, "forbidden", "forbidden")
		} else {
			failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		}
		return
	}
	qrPNG, qrAvailable := generateExportQRPNG(config)
	meta, err := opts.Artifacts.Put(mcpaccess.ExportArtifactInput{
		ActorID: action.ActorID, ProfileID: params.ProfileID,
		Filename: "avari-" + params.ProfileID + ".conf",
		Config:   config, QRPNG: qrPNG, Now: now,
	})
	if err != nil {
		zeroExportBytes(config)
		zeroExportBytes(qrPNG)
		failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		return
	}
	configBase64 := base64.StdEncoding.EncodeToString(config)
	qrBase64 := ""
	if qrAvailable && len(qrPNG) > 0 {
		qrBase64 = base64.StdEncoding.EncodeToString(qrPNG)
	}
	zeroExportBytes(config)
	zeroExportBytes(qrPNG)
	expiresAt := meta.ExpiresAt.UTC().Format(time.RFC3339)
	resultJSON, err := json.Marshal(map[string]any{
		"operation_id": action.OperationID, "status": "Applied", "tool": action.Tool,
		"profile_id": params.ProfileID, "artifact_id": meta.ID, "filename": meta.Filename,
		"size": meta.Size, "sha256": meta.SHA256, "qr_available": meta.QRAvailable, "expires_at": expiresAt,
	})
	if err != nil {
		opts.Artifacts.Discard(action.ActorID, meta.ID)
		failMCPExport(w, r, auth, action, params.ProfileID, "Error", "unavailable", http.StatusServiceUnavailable, "unavailable", "export unavailable")
		return
	}
	updated, err := auth.Accounts.FinishMCPPendingAction(ctx, action.ID, accounts.MCPPendingStatusApplied, resultJSON, now)
	if err != nil {
		opts.Artifacts.Discard(action.ActorID, meta.ID)
		auditMCPExportArtifact(ctx, auth, action, "Error",
			"action_id="+action.ID+" profile_id="+params.ProfileID+" reason=finish_failed outcome=Error")
		writeAuthError(w, http.StatusServiceUnavailable, "unavailable", "confirmation unavailable")
		return
	}
	detail := "action_id=" + action.ID + " profile_id=" + params.ProfileID + " artifact_id=" + meta.ID +
		" size=" + strconv.Itoa(meta.Size) + " qr_available=" + strconv.FormatBool(meta.QRAvailable) +
		" sha256=" + meta.SHA256 + " outcome=Allowed"
	auditMCPExportArtifact(ctx, auth, action, "Allowed", detail)
	body := pendingActionResponse(updated)
	artifact := map[string]any{
		"filename": meta.Filename, "config_base64": configBase64,
		"qr_available": meta.QRAvailable, "size": meta.Size,
		"sha256": meta.SHA256, "expires_at": expiresAt,
	}
	if meta.QRAvailable && qrBase64 != "" {
		artifact["qr_png_base64"] = qrBase64
	}
	body["artifact"] = artifact
	writeJSON(w, http.StatusOK, body)
}

func validProfileID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			continue
		}
		return false
	}
	return true
}
