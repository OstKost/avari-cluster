package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type sessionCommandRequest struct {
	Grant   string               `json:"grant"`
	Command trust.SessionCommand `json:"command"`
	Payload json.RawMessage      `json:"payload"`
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
		var input sessionCommandRequest
		mediaType := r.Header.Get("Content-Type")
		if mediaType != "application/json" {
			writeAuthError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "JSON required")
			return
		}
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
		cmd := profiles.Command{OperationID: input.Command.OperationID, ProfileID: input.Command.ProfileID, OwnerID: input.Command.OwnerID, ExpectedVersion: input.Command.ExpectedVersion}
		switch input.Command.Action {
		case "create", "critical:create":
			var payload struct {
				Protocol string `json:"protocol"`
			}
			pd := json.NewDecoder(bytes.NewReader(input.Payload))
			pd.DisallowUnknownFields()
			if pd.Decode(&payload) != nil || pd.Decode(new(any)) == nil || payload.Protocol == "" {
				writeAuthError(w, http.StatusBadRequest, "invalid_request", "invalid create payload")
				return
			}
			cmd.Kind = profiles.Create
			cmd.Protocol = payload.Protocol
		case "revoke":
			cmd.Kind = profiles.Revoke
		case "rotate", "critical:rotate":
			cmd.Kind = profiles.Rotate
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
		writeAuthJSON(w, http.StatusAccepted, map[string]string{"operation_id": cmd.OperationID})
	})
	return nil
}
