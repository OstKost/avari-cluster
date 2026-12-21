package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// CatalogReadAuth verifies the caller's grant and policy for this exact
// request. Operator TLS or an operation-status grant alone is insufficient.
type CatalogReadAuth func(*http.Request) (catalog.ReadScope, error)

func RegisterUserReads(mux *http.ServeMux, users *catalog.Catalog, authorize CatalogReadAuth) error {
	if mux == nil || users == nil || authorize == nil {
		return errors.New("catalog reader and authorization required")
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		scope, err := authorize(r)
		if err != nil {
			write(w, 403, response{Error: "forbidden"})
			return
		}
		id := r.PathValue("id")
		after, limit, err := userPageQuery(r.URL.RawQuery, id != "")
		if err != nil {
			write(w, 400, response{Error: "invalid request"})
			return
		}
		var result any
		if id == "" {
			result, err = users.List(r.Context(), scope, after, limit)
		} else {
			result, err = users.Get(r.Context(), scope, id)
		}
		switch {
		case errors.Is(err, catalog.ErrInvalid):
			write(w, 400, response{Error: "invalid request"})
		case errors.Is(err, trust.ErrUnauthorized):
			write(w, 403, response{Error: "forbidden"})
		case errors.Is(err, catalog.ErrNotFound):
			write(w, 404, response{Error: "not found"})
		case err != nil:
			write(w, 503, response{Error: "catalog unavailable"})
		default:
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
		}
	}
	mux.HandleFunc("GET /api/v1/users", handler)
	mux.HandleFunc("GET /api/v1/users/{id}", handler)
	return nil
}

func userPageQuery(raw string, detail bool) (string, int, error) {
	q, err := url.ParseQuery(raw)
	if err != nil || detail && raw != "" {
		return "", 0, catalog.ErrInvalid
	}
	limit := 50
	for key, values := range q {
		if len(values) != 1 || values[0] == "" {
			return "", 0, catalog.ErrInvalid
		}
		switch key {
		case "after":
		case "limit":
			limit, err = strconv.Atoi(values[0])
			if err != nil {
				return "", 0, catalog.ErrInvalid
			}
		default:
			return "", 0, catalog.ErrInvalid
		}
	}
	return q.Get("after"), limit, nil
}
