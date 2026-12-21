package httpapi_test

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	jose "github.com/go-jose/go-jose/v4"
)

func TestCatalogHTTPReads(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key := func() ed25519.PrivateKey { _, k, err := ed25519.GenerateKey(nil); check(err); return k }
	root := key()
	sign := func(typ string, fields ...any) string {
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: root}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
		check(err)
		payload, err := json.Marshal(append([]any{typ, "lab", "a"}, fields...))
		check(err)
		msg, err := signer.Sign(payload)
		check(err)
		token, err := msg.CompactSerialize()
		check(err)
		return token
	}
	reg, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "lab", root.Public().(ed25519.PublicKey))
	check(err)
	defer reg.Close()
	spki, err := x509.MarshalPKIXPublicKey(key().Public())
	check(err)
	check(reg.ApplyMembership(ctx, sign("avari-node-event-v1", 1, "enroll", spki, key().Public())))
	c, err := catalog.Open(ctx, reg, "a")
	check(err)
	check(c.ApplyEpoch(ctx, sign("avari-catalog-epoch-v1", 1)))
	visible, err := c.Import(ctx, 1, catalog.Import{Source: "keys", LegacyID: "private-source-id", Name: "Ana"})
	check(err)
	hidden, err := c.Create(ctx, 1, "op", "Hidden")
	check(err)
	mux := http.NewServeMux()
	if httpapi.RegisterUserReads(mux, c, nil) == nil {
		t.Fatal("missing authorization accepted")
	}
	check(httpapi.RegisterUserReads(mux, c, func(r *http.Request) (catalog.ReadScope, error) {
		if r.Header.Get("Authorization") != "synthetic" {
			return catalog.ReadScope{}, trust.ErrUnauthorized
		}
		return catalog.ReadScope{Cluster: "lab", Owner: "a", Epoch: 1, IDs: []string{visible.ID}}, nil
	}))
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	check(err)
	router, err := legacy.NewRouter(doc)
	check(err)
	get := func(path string, auth bool, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/users"+path, nil)
		if auth {
			req.Header.Set("Authorization", "synthetic")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(body, "private-source-id") || strings.Contains(body, hidden.ID) || strings.Contains(body, "Hidden") || strings.Contains(body, "Ana") != (status == 200) {
			t.Fatalf("%s: %d %s", path, rec.Code, body)
		}
		route, params, err := router.FindRoute(req)
		check(err)
		input := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route}
		out := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: status, Header: rec.Header()}
		out.SetBodyBytes(rec.Body.Bytes())
		check(openapi3filter.ValidateResponse(ctx, out))
	}
	get("", false, 403)
	get("/"+visible.ID, false, 403)
	get("", true, 200)
	get("?limit=1", true, 200)
	get("/"+visible.ID, true, 200)
	get("/"+hidden.ID, true, 404)
	for _, path := range []string{"?limit=101", "?limit=0", "?limit=1&limit=2", "?after=bad", "?all=true", "/bad", "/" + visible.ID + "?limit=1"} {
		get(path, true, 400)
	}
	_, err = c.Delete(ctx, 1, "delete", visible.ID, 1)
	check(err)
	get("/"+visible.ID, true, 404)
	check(c.ApplyEpoch(ctx, sign("avari-catalog-epoch-v1", 2)))
	get("", true, 403)
}
