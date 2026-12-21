package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type catalogSubmitFunc func(context.Context, trust.CatalogCommand, []byte) error

func (f catalogSubmitFunc) AcceptSigned(ctx context.Context, c trust.CatalogCommand, e []byte) error {
	return f(ctx, c, e)
}

func TestCatalogWriteAdmission(t *testing.T) {
	const id = "de305d54-75b4-431b-adb2-eb6b9e546014"
	const path = "/api/v1/users"
	const base = `"operation_id":"op","owner_id":"a","catalog_epoch":2,"envelope":"YWJj"`
	for _, tc := range []struct {
		method, path, fields, action string
		status                       int
	}{
		{"POST", path, `,"name":"Ana"`, "create", 202},
		{"PATCH", path + "/" + id, `,"name":"Eva","expected_version":1`, "rename", 202},
		{"DELETE", path + "/" + id, `,"expected_version":1`, "delete", 202},
		{"DELETE", path + "/" + id, `,"expected_version":1,"name":"Eva"`, "", 400},
		{"PATCH", path + "/" + id, `,"name":"Eva"`, "", 400},
		{"POST", path, `,"name":"Ana","catalog_epoch":3`, "", 400},
	} {
		mux := http.NewServeMux()
		calls := 0
		err := RegisterUserWrites(mux, catalogSubmitFunc(func(_ context.Context, c trust.CatalogCommand, e []byte) error {
			calls++
			if c.Action != tc.action || c.Operation != "op" || c.Owner != "a" || c.Epoch != 2 || string(e) != "abc" || tc.method != "POST" && c.User != id {
				t.Fatal(c)
			}
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{"+base+tc.fields+"}"))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		wantCalls := 0
		if tc.status == 202 {
			wantCalls = 1
		}
		if out.Code != tc.status || calls != wantCalls {
			t.Fatalf("%s %s: %d calls=%d", tc.method, tc.path, out.Code, calls)
		}
		if tc.status == 202 && out.Header().Get("Location") != "/api/v1/operations/op?kind=catalog" {
			t.Fatal("missing operation URL")
		}
	}
}
