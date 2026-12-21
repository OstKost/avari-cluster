package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/google/uuid"
)

type CatalogSubmitter interface {
	AcceptSigned(context.Context, trust.CatalogCommand, []byte) error
}

type catalogCommandInput struct {
	Operation string `json:"operation_id"`
	Owner     string `json:"owner_id"`
	Epoch     int64  `json:"catalog_epoch"`
	Envelope  []byte `json:"envelope"`
}
type catalogCreateRequest struct {
	catalogCommandInput
	Name string `json:"name"`
}
type catalogRenameRequest struct {
	catalogCreateRequest
	Expected int64 `json:"expected_version"`
}
type catalogDeleteRequest struct {
	catalogCommandInput
	Expected int64 `json:"expected_version"`
}

// RegisterUserWrites registers admission only. The caller must mount these
// routes behind authenticated transport and provide operation status routing.
func RegisterUserWrites(mux *http.ServeMux, submitter CatalogSubmitter) error {
	if mux == nil || submitter == nil {
		return errors.New("catalog submitter required")
	}
	register := func(pattern, action string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			var base catalogCommandInput
			cmd := trust.CatalogCommand{Action: action, User: r.PathValue("id")}
			switch action {
			case "create":
				var input catalogCreateRequest
				if !decode(w, r, &input) {
					return
				}
				base, cmd.Name = input.catalogCommandInput, input.Name
			case "rename":
				var input catalogRenameRequest
				if !decode(w, r, &input) {
					return
				}
				base, cmd.Name, cmd.Expected = input.catalogCommandInput, input.Name, input.Expected
			case "delete":
				var input catalogDeleteRequest
				if !decode(w, r, &input) {
					return
				}
				base, cmd.Expected = input.catalogCommandInput, input.Expected
			}
			cmd.Operation, cmd.Owner, cmd.Epoch = base.Operation, base.Owner, base.Epoch
			id, err := uuid.Parse(cmd.User)
			if r.URL.RawQuery != "" || !validID(cmd.Operation) || !validID(cmd.Owner) || cmd.Epoch < 1 || len(base.Envelope) == 0 || len(base.Envelope) > 65536 ||
				(action != "create" && (err != nil || id.String() != cmd.User || cmd.Expected < 1 || cmd.Expected == 1<<63-1)) ||
				(action != "delete" && (cmd.Name == "" || strings.TrimSpace(cmd.Name) != cmd.Name || strings.ContainsRune(cmd.Name, 0))) {
				write(w, 400, response{Error: "invalid request"})
				return
			}
			switch err := submitter.AcceptSigned(r.Context(), cmd, base.Envelope); {
			case err == nil:
				w.Header().Set("Location", "/api/v1/operations/"+cmd.Operation+"?kind=catalog")
				write(w, 202, response{OperationID: cmd.Operation})
			case errors.Is(err, trust.ErrUnauthorized):
				write(w, 403, response{Error: "forbidden"})
			case errors.Is(err, catalog.ErrConflict):
				write(w, 409, response{Error: "operation ID conflict"})
			case errors.Is(err, catalog.ErrEpoch):
				write(w, 503, response{Error: "catalog assignment unavailable"})
			default:
				write(w, 500, response{Error: "operation unavailable"})
			}
		})
	}
	register("POST /api/v1/users", "create")
	register("PATCH /api/v1/users/{id}", "rename")
	register("DELETE /api/v1/users/{id}", "delete")
	return nil
}
