package httpapi_test

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// Draft wire fixtures, independent of routing and grant enforcement in Node.
func TestUsersDraftContract(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	const list = "/api/v1/users"
	const id = "de305d54-75b4-431b-adb2-eb6b9e546014"
	const item = list + "/" + id
	const base = `"operation_id":"op","owner_id":"a","catalog_epoch":2,"envelope":"YWJj"`
	const create = `{` + base + `,"name":"Ana"}`
	const edit = `{` + base + `,"expected_version":1,"name":"Eva"}`
	const remove = `{` + base + `,"expected_version":2}`
	const user = `{"id":"` + id + `","name":"Ana","version":1}`
	const meta = `"owner_id":"a","catalog_epoch":2,"stale":true`
	const page = `{` + meta + `,"users":[` + user + `]}`
	const detail = `{` + meta + `,"user":` + user + `}`
	const operation = "/api/v1/operations/op"
	const result = `{"operation_id":"op","status":"Applied","user_result":{"user_id":"` + id + `","version":1}}`
	const accepted = `{"operation_id":"op"}`
	for _, tc := range []struct {
		name, method, path, body, response string
		status                             int
		badRequest, badResponse            bool
	}{
		{"created UUID", "GET", operation, "", result, 200, false, false},
		{"rejected UUID", "GET", operation, "", strings.Replace(result, "Applied", "Rejected", 1), 422, false, true},
		{"premature UUID", "GET", operation, "", strings.Replace(result, "Applied", "Applying", 1), 200, false, true},
		{"list", "GET", list + "?limit=5&after=" + id, "", page, 200, false, false},
		{"get", "GET", item, "", detail, 200, false, false},
		{"create", "POST", list, create, accepted, 202, false, false},
		{"rename", "PATCH", item, edit, accepted, 202, false, false},
		{"delete", "DELETE", item, remove, accepted, 202, false, false},
		{"empty signature", "POST", list, strings.Replace(create, "YWJj", "", 1), "", 0, true, false},
		{"blank name", "POST", list, strings.Replace(create, "Ana", " ", 1), "", 0, true, false},
		{"no version", "PATCH", item, create, "", 0, true, false},
		{"no epoch", "DELETE", item, strings.Replace(remove, `"catalog_epoch":2,`, "", 1), "", 0, true, false},
		{"grant injection", "POST", list, strings.Replace(create, "}", `,"role":"admin"}`, 1), "", 0, true, false},
		{"invalid id", "GET", list + "/not-uuid", "", "", 0, true, false},
		{"unbounded", "GET", list + "?limit=0", "", "", 0, true, false},
		{"freshness omitted", "GET", list, "", strings.Replace(page, `"stale":true,`, "", 1), 200, false, true},
		{"secret in result", "GET", item, "", strings.Replace(detail, `"version":1`, `"version":1,"secret":"x"`, 1), 200, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			route, params, err := router.FindRoute(req)
			if err != nil {
				t.Fatal(err)
			}
			input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
			err = openapi3filter.ValidateRequest(t.Context(), input)
			if (err != nil) != tc.badRequest {
				t.Fatalf("request: %v", err)
			}
			if tc.badRequest {
				return
			}
			if route.Operation.Responses.Status(tc.status) == nil {
				t.Fatal("missing response")
			}
			if tc.method == "GET" && tc.path != operation && (route.Operation.Security == nil || len(*route.Operation.Security) == 0) {
				t.Fatal("missing read security")
			}
			output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: tc.status, Header: map[string][]string{"Content-Type": {"application/json"}}}
			output.SetBodyBytes([]byte(tc.response))
			err = openapi3filter.ValidateResponse(t.Context(), output)
			if (err != nil) != tc.badResponse {
				t.Fatalf("response: %v", err)
			}
		})
	}
}

func TestCatalogEnvelopeSize(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schema := doc.Components.Schemas["CatalogEnvelope"].Value
	for _, n := range []int{0, 1, 2, 3, 65534, 65535, 65536, 65537, 65538, 65539} {
		encoded := base64.StdEncoding.EncodeToString(make([]byte, n))
		err := schema.VisitJSON(encoded)
		if (err == nil) != (n > 0 && n <= 65536) {
			t.Errorf("decoded length %d: unexpected validation outcome", n)
		}
	}
	for _, invalid := range []string{"!!!!", "abc", "=AAA", "AA==AAAA"} {
		if schema.VisitJSON(invalid) == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}
