// Package httpapi provides the Node client API handlers.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/protocols"
)

type Submitter interface {
	Submit(context.Context, profiles.Command, []byte) (bool, error)
}
type StatusReader interface {
	OperationStatus(context.Context, string) (string, error)
}
type ReadAuthorizer interface {
	AuthorizeOperation(context.Context, *http.Request, string) error
}

type handler struct {
	submitter Submitter
	reader    StatusReader
	readAuth  ReadAuthorizer
}

// New requires an independent read authorizer in addition to command verification.
// TLS and session authentication must be configured by the server composition.
func New(submitter Submitter, reader StatusReader, readAuth ReadAuthorizer) (http.Handler, error) {
	if submitter == nil || reader == nil || readAuth == nil {
		return nil, errors.New("submitter, status reader and read authorizer are required")
	}
	h := &handler{submitter: submitter, reader: reader, readAuth: readAuth}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/profiles", h.create)
	mux.HandleFunc("DELETE /api/v1/profiles/{id}", h.change(profiles.Revoke))
	mux.HandleFunc("POST /api/v1/profiles/{id}/rotate", h.change(profiles.Rotate))
	mux.HandleFunc("GET /api/v1/operations/{id}", h.operation)
	return mux, nil
}

type createRequest struct {
	OperationID string `json:"operation_id"`
	ProfileID   string `json:"profile_id"`
	OwnerID     string `json:"owner_id"`
	Protocol    string `json:"protocol"`
	Envelope    []byte `json:"envelope"`
}
type revokeRequest struct {
	OperationID     string `json:"operation_id"`
	OwnerID         string `json:"owner_id"`
	ExpectedVersion uint64 `json:"expected_version"`
	Envelope        []byte `json:"envelope"`
}

type response struct {
	OperationID string          `json:"operation_id,omitempty"`
	Status      string          `json:"status,omitempty"`
	UserResult  *userResult     `json:"user_result,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"`
	Error       string          `json:"error,omitempty"`
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var input createRequest
	if !decode(w, r, &input) {
		return
	}
	protocol, ok := protocols.Canonical(input.Protocol)
	if !ok || protocol != input.Protocol {
		// Legacy signed commands bind the protocol string in the signature;
		// accept only canonical runtime IDs at this boundary.
		write(w, http.StatusBadRequest, response{Error: "invalid request"})
		return
	}
	cmd := profiles.Command{OperationID: input.OperationID, ProfileID: input.ProfileID, OwnerID: input.OwnerID, Protocol: input.Protocol, Kind: profiles.Create}
	h.submit(w, r, cmd, input.Envelope)
}

func (h *handler) change(kind profiles.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input revokeRequest
		if !decode(w, r, &input) {
			return
		}
		cmd := profiles.Command{OperationID: input.OperationID, ProfileID: r.PathValue("id"), OwnerID: input.OwnerID, ExpectedVersion: input.ExpectedVersion, Kind: kind}
		h.submit(w, r, cmd, input.Envelope)
	}

}
func (h *handler) submit(w http.ResponseWriter, r *http.Request, cmd profiles.Command, envelope []byte) {
	if !validID(cmd.OperationID) || !validID(cmd.ProfileID) || !validID(cmd.OwnerID) {
		write(w, http.StatusBadRequest, response{Error: "invalid request"})
		return
	}
	_, err := h.submitter.Submit(r.Context(), cmd, envelope)
	if err != nil {
		switch {
		case errors.Is(err, profiles.ErrInvalid):
			write(w, http.StatusBadRequest, response{Error: "invalid request"})
		case errors.Is(err, commands.ErrAuthorization):
			write(w, http.StatusForbidden, response{Error: "forbidden"})
		case errors.Is(err, profiles.ErrOperationIDReuse), errors.Is(err, profiles.ErrEnvelopeMismatch):
			write(w, http.StatusConflict, response{Error: "operation ID conflict"})
		default:
			write(w, http.StatusInternalServerError, response{Error: "operation unavailable"})
		}
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+cmd.OperationID)
	write(w, http.StatusAccepted, response{OperationID: cmd.OperationID})
}

func (h *handler) operation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(id) {
		write(w, http.StatusBadRequest, response{Error: "invalid request"})
		return
	}
	if err := h.readAuth.AuthorizeOperation(r.Context(), r, id); err != nil {
		write(w, http.StatusForbidden, response{Error: "forbidden"})
		return
	}
	if detail, ok := h.reader.(interface {
		OperationResult(context.Context, string) (string, json.RawMessage, error)
	}); ok {
		status, result, err := detail.OperationResult(r.Context(), id)
		if errors.Is(err, profiles.ErrNotFound) {
			write(w, http.StatusNotFound, response{Error: "operation not found"})
			return
		}
		if err != nil {
			write(w, http.StatusInternalServerError, response{Error: "operation unavailable"})
			return
		}
		code := http.StatusOK
		if status == string(profiles.DecisionRejected) {
			code = http.StatusUnprocessableEntity
		}
		write(w, code, response{OperationID: id, Status: status, Result: result})
		return
	}
	status, err := h.reader.OperationStatus(r.Context(), id)
	if errors.Is(err, profiles.ErrNotFound) {
		write(w, http.StatusNotFound, response{Error: "operation not found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{Error: "operation unavailable"})
		return
	}
	// Preserve the closed v1 success enum for existing readers.
	code := http.StatusOK
	if status == string(profiles.DecisionRejected) {
		code = http.StatusUnprocessableEntity
	}
	write(w, code, response{OperationID: id, Status: status})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		write(w, http.StatusUnsupportedMediaType, response{Error: "JSON required"})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
	body, err := io.ReadAll(r.Body)
	if err != nil || !validFields(body, dst) || json.Unmarshal(body, dst) != nil {
		write(w, http.StatusBadRequest, response{Error: "invalid request"})
		return false
	}
	return true
}

func validFields(body []byte, dst any) bool {
	allowed := map[string]bool{"operation_id": true, "owner_id": true, "envelope": true}
	switch dst.(type) {
	case *catalogCreateRequest:
		allowed["catalog_epoch"] = true
		allowed["name"] = true
	case *catalogRenameRequest:
		allowed["catalog_epoch"] = true
		allowed["name"] = true
		allowed["expected_version"] = true
	case *catalogDeleteRequest:
		allowed["catalog_epoch"] = true
		allowed["expected_version"] = true
	case *createRequest:
		allowed["profile_id"] = true
		allowed["protocol"] = true
	case *revokeRequest:
		allowed["expected_version"] = true
	default:
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(allowed))
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		key, ok := token.(string)
		if !ok || !allowed[key] || seen[key] {
			return false
		}
		seen[key] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return false
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return false
	}
	_, err = decoder.Token()
	return err == io.EOF
}

func validID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func write(w http.ResponseWriter, status int, result response) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
