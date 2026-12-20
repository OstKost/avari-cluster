package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

func TestOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(filepath.Join("..", "..", "..", "..", "api", "openapi.yaml"))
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
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cmdAuth := &commandAuth{allowed: true}
	read := &readAuth{allowed: true}
	service, err := commands.New("node-a", store, cmdAuth)
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, read)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op-3", OwnerID: "node-b", ProfileID: "p-3", Kind: profiles.Create, Protocol: "awg"}
	envelope := []byte(`["grant","signature"]`)
	if _, err := store.AcceptSigned(ctx, cmd, envelope); err != nil {
		t.Fatal(err)
	}
	digest, err := profiles.RejectionDigest(cmd, envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ImportDecision(ctx, cmd.OwnerID, cmd.OperationID, profiles.Decision{Status: profiles.DecisionRejected, RejectionDigest: digest}); err != nil {
		t.Fatal(err)
	}
	create := `{"operation_id":"op-1","profile_id":"p-1","owner_id":"node-b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`
	revoke := `{"operation_id":"op-2","owner_id":"node-b","expected_version":1,"envelope":"c2lnbmVkOm9wLTI="}`
	tests := []struct {
		name, method, path, body string
		status                   int
		validateRequest          bool
	}{
		{"create", http.MethodPost, "/api/v1/profiles", create, http.StatusAccepted, true},
		{"operation", http.MethodGet, "/api/v1/operations/op-1", "", http.StatusOK, true},
		{"conflict", http.MethodPost, "/api/v1/profiles", strings.Replace(create, `"p-1"`, `"p-2"`, 1), http.StatusConflict, true},
		{"revoke", http.MethodDelete, "/api/v1/profiles/p-1", revoke, http.StatusAccepted, true},
		{"rejected", http.MethodGet, "/api/v1/operations/op-3", "", http.StatusUnprocessableEntity, true},
		{"missing", http.MethodGet, "/api/v1/operations/absent", "", http.StatusNotFound, true},
		{"bad payload", http.MethodPost, "/api/v1/profiles", `{}`, http.StatusBadRequest, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.method != http.MethodGet {
				req.Header.Set("Content-Type", "application/json")
			}
			route, params, err := router.FindRoute(req)
			if err != nil {
				t.Fatal(err)
			}
			input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route}
			if tc.validateRequest {
				if err := openapi3filter.ValidateRequest(ctx, input); err != nil {
					t.Fatalf("request contract: %v", err)
				}
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if tc.name == "rejected" && !strings.Contains(w.Body.String(), `"status":"Rejected"`) {
				t.Fatal(w.Body.String())
			}
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: w.Code, Header: w.Header()}
			output.SetBodyBytes(w.Body.Bytes())
			if err := openapi3filter.ValidateResponse(ctx, output); err != nil {
				t.Fatalf("response contract: %v", err)
			}
		})
	}
	t.Run("denied operation", func(t *testing.T) {
		read.allowed = false
		req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/op-1", nil)
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatal(err)
		}
		input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: w.Code, Header: w.Header()}
		output.SetBodyBytes(w.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, output); err != nil {
			t.Fatalf("response contract: %v", err)
		}
	})
}

func TestOperationResponseStates(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schema := doc.Paths.Find("/api/v1/operations/{id}").Get.Responses.Status(200).Value.Content.Get("application/json").Schema.Value
	if schema.VisitJSON(map[string]any{"operation_id": "op-3", "status": string(storage.Rejected)}) == nil {
		t.Fatal("Rejected must not expand the v1 success enum")
	}
	for _, status := range []storage.Status{storage.AcceptedLocally, storage.Applying, storage.Applied, storage.Conflict} {
		response := map[string]any{"operation_id": "op-1", "status": string(status)}
		if err := schema.VisitJSON(response); err != nil {
			t.Fatal(err)
		}
		for field := range response {
			value := response[field]
			delete(response, field)
			if schema.VisitJSON(response) == nil {
				t.Fatalf("accepted response without %s", field)
			}
			response[field] = value
		}
	}
}
