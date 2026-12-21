package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
)

type CatalogOperationReader interface {
	Operation(context.Context, string) (catalog.Decision, error)
}
type userResult struct {
	ID      string `json:"user_id"`
	Version int64  `json:"version"`
}

// WithCatalogOperations preserves the profile operation route and selects
// catalog receipts explicitly, even when operation identifiers coincide.
func WithCatalogOperations(fallback http.Handler, reader CatalogOperationReader, auth ReadAuthorizer) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", fallback)
	mux.HandleFunc("GET /api/v1/operations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "kind=catalog" {
			fallback.ServeHTTP(w, r)
			return
		}
		id := r.PathValue("id")
		if !validID(id) {
			write(w, 400, response{Error: "invalid request"})
			return
		}
		if auth.AuthorizeOperation(r.Context(), r, id) != nil {
			write(w, 403, response{Error: "forbidden"})
			return
		}
		receipt, err := reader.Operation(r.Context(), id)
		switch {
		case errors.Is(err, catalog.ErrNotFound):
			write(w, 404, response{Error: "operation not found"})
		case err != nil:
			write(w, 500, response{Error: "operation unavailable"})
		default:
			result := response{OperationID: id, Status: receipt.Status}
			status := http.StatusOK
			switch receipt.Status {
			case "Applied":
				result.UserResult = &userResult{receipt.ID, receipt.Version}
			case "Rejected":
				status = http.StatusUnprocessableEntity
			}
			write(w, status, result)
		}
	})
	return mux
}
