package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
)

type catalogReceipt struct{ catalog.Decision }

func (r catalogReceipt) Operation(context.Context, string) (catalog.Decision, error) {
	return r.Decision, nil
}

type catalogStatusAuth bool

func (a catalogStatusAuth) AuthorizeOperation(context.Context, *http.Request, string) error {
	if !a {
		return catalog.ErrNotFound
	}
	return nil
}

func TestCatalogOperationSelection(t *testing.T) {
	for _, tc := range []struct {
		query, state string
		allowed      bool
		code         int
		result       bool
	}{
		{"", "Applied", true, 204, false},
		{"?kind=catalog", "Applied", false, 403, false},
		{"?kind=catalog", "AcceptedLocally", true, 200, false},
		{"?kind=catalog", "Rejected", true, 422, false},
		{"?kind=catalog", "Applied", true, 200, true},
	} {
		fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
		handler := WithCatalogOperations(fallback, catalogReceipt{catalog.Decision{Status: tc.state, ID: "de305d54-75b4-431b-adb2-eb6b9e546014", Version: 1}}, catalogStatusAuth(tc.allowed))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/operations/op"+tc.query, nil))
		if response.Code != tc.code || strings.Contains(response.Body.String(), "user_result") != tc.result {
			t.Fatalf("%+v: %d %s", tc, response.Code, response.Body.String())
		}
	}
}
