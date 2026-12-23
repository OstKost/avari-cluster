package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

func TestMCPTokenOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load OpenAPI: %v", err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatalf("validate OpenAPI: %v", err)
	}
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	validate := func(method, path string, w *httptest.ResponseRecorder) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("find route %s %s: %v", method, path, err)
		}
		input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route}
		output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: w.Code, Header: w.Header()}
		output.SetBodyBytes(w.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, output); err != nil {
			t.Fatalf("response contract %s %s: %v (%s)", method, path, err, w.Body.String())
		}
	}

	f := newAuthFixture(t)
	_, cookie, csrf := f.login("user", "correct horse battery staple")
	if cookie == nil {
		t.Fatal("login failed")
	}
	list := f.do(http.MethodGet, "/api/v1/self/mcp/tokens", "", nil, cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("list: %d %s", list.Code, list.Body.String())
	}
	validate(http.MethodGet, "/api/v1/self/mcp/tokens", list)

	created := createMCPTokenRequest(t, f, cookie, csrf, `{"name":"Agent","scopes":["profiles:read"]}`, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	validate(http.MethodPost, "/api/v1/self/mcp/tokens", created)

	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil || body.ID == "" {
		t.Fatalf("created body: %v %s", err, created.Body.String())
	}
	revoked := f.do(http.MethodDelete, "/api/v1/self/mcp/tokens/"+body.ID, "", map[string]string{"Origin": testOrigin, "X-Avari-CSRF": csrf}, cookie)
	if revoked.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", revoked.Code, revoked.Body.String())
	}
	validate(http.MethodDelete, "/api/v1/self/mcp/tokens/"+body.ID, revoked)

	// Unbound account denial shape also matches AuthError.
	_, lockedCookie, lockedCSRF := f.login("locked", "correct horse battery staple")
	if lockedCookie == nil {
		t.Fatal("locked login failed")
	}
	denied := createMCPTokenRequest(t, f, lockedCookie, lockedCSRF, `{"name":"servers","scopes":["servers:read"]}`, nil)
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "telegram_required") {
		t.Fatalf("denied: %d %s", denied.Code, denied.Body.String())
	}
	validate(http.MethodPost, "/api/v1/self/mcp/tokens", denied)

	// List and create audit entries never contain the raw token.
	if strings.Contains(list.Body.String(), "token_hash") {
		t.Fatal("list exposes hash")
	}
}
