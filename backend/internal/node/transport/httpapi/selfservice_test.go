package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/selfservice"
	_ "modernc.org/sqlite"
)

type httpProfileCounter struct{ count int64 }

func (c *httpProfileCounter) ActiveProfileCount(context.Context, string) (int64, error) {
	return c.count, nil
}

type httpProfileCreator struct {
	calls []selfservice.ProfileCreateCommand
}

func (c *httpProfileCreator) CreateProfile(_ context.Context, cmd selfservice.ProfileCreateCommand) (selfservice.ProfileCreateResult, error) {
	c.calls = append(c.calls, cmd)
	return selfservice.ProfileCreateResult{Status: "applied"}, nil
}

func newSelfServiceHTTP(t *testing.T) (*http.ServeMux, *http.ServeMux, *selfservice.Store, *httpProfileCreator) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "selfservice-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	store, err := selfservice.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	creator := &httpProfileCreator{}
	service, err := selfservice.NewService(store, &httpProfileCounter{}, creator)
	if err != nil {
		t.Fatal(err)
	}
	selfMux := http.NewServeMux()
	if err := RegisterSelfService(selfMux, service, &fakeV08Auth{principal: "acc-1", allow: map[string]bool{
		"self:limit:read": true, "self:profile:create": true, "self:request:read": true, "self:request:create": true,
	}}); err != nil {
		t.Fatal(err)
	}
	adminMux := http.NewServeMux()
	if err := RegisterSelfService(adminMux, service, &fakeV08Auth{principal: "admin-1", allow: map[string]bool{
		"limit:read": true, "limit:write": true, "request:read": true, "request:decide": true,
	}}); err != nil {
		t.Fatal(err)
	}
	return selfMux, adminMux, store, creator
}

func TestSelfServiceHTTPFlows(t *testing.T) {
	ctx := context.Background()
	selfMux, adminMux, store, creator := newSelfServiceHTTP(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := store.EnsureLimit(ctx, "acc-1", []string{selfservice.RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	// Limits read.
	rec := doJSON(selfMux, "GET", "/api/v1/self-service/limits", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"limit":6`)) {
		t.Fatalf("limits=%d %s", rec.Code, rec.Body.String())
	}
	// Create profile within limit.
	createBody := `{"operation_id":"op-p1","expected_limit_version":1,"profile":{"profile_id":"prof-1","name":"phone","protocol":"awg","owner_id":"node-a"}}`
	rec = doJSON(selfMux, "POST", "/api/v1/self-service/profiles", createBody)
	if rec.Code != http.StatusAccepted || !bytes.Contains(rec.Body.Bytes(), []byte(`"status":"committed"`)) || len(creator.calls) != 1 {
		t.Fatalf("create profile=%d %s calls=%d", rec.Code, rec.Body.String(), len(creator.calls))
	}
	rec = doJSON(selfMux, "POST", "/api/v1/self-service/profiles", createBody)
	if rec.Code != http.StatusAccepted || len(creator.calls) != 1 {
		t.Fatalf("repeat create=%d calls=%d", rec.Code, len(creator.calls))
	}
	// Secrets rejected with 422 and no extra creator call.
	rec = doJSON(selfMux, "POST", "/api/v1/self-service/profiles", `{"operation_id":"op-p2","expected_limit_version":1,"profile":{"name":"x","protocol":"awg","owner_id":"node-a","private_key":"leak"}}`)
	if rec.Code != http.StatusUnprocessableEntity || len(creator.calls) != 1 {
		t.Fatalf("secret profile=%d %s", rec.Code, rec.Body.String())
	}
	// Request flow.
	reqBody := `{"operation_id":"op-req-1","requested_profile":{"name":"laptop","protocol":"awg","owner_id":"node-a"},"reason":"new device","device":"Mac"}`
	rec = doJSON(selfMux, "POST", "/api/v1/self-service/requests", reqBody)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"status":"pending"`)) {
		t.Fatalf("create request=%d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		RequestID string `json:"request_id"`
	}
	if err := jsonUnmarshal(rec.Body.Bytes(), &created); err != nil || created.RequestID == "" {
		t.Fatalf("decode request id: %v body=%s", err, rec.Body.String())
	}
	rec = doJSON(selfMux, "GET", "/api/v1/self-service/requests/"+created.RequestID, "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"request_id"`)) {
		t.Fatalf("own request=%d %s", rec.Code, rec.Body.String())
	}
	// Foreign account cannot read the request.
	otherMux := http.NewServeMux()
	if err := RegisterSelfService(otherMux, mustSelfService(t, store, creator), &fakeV08Auth{principal: "acc-2", allow: map[string]bool{"self:request:read": true}}); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(otherMux, "GET", "/api/v1/self-service/requests/"+created.RequestID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign request=%d %s", rec.Code, rec.Body.String())
	}
	// Admin limit read/update.
	rec = doJSON(adminMux, "GET", "/api/v1/admin/self-service/limits/acc-1", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"version":1`)) {
		t.Fatalf("admin limit=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "PUT", "/api/v1/admin/self-service/limits/acc-1", `{"operation_id":"op-lim-1","expected_version":1,"limit":10,"unlimited":false,"reason":"increase"}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"limit":10`)) {
		t.Fatalf("update limit=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "PUT", "/api/v1/admin/self-service/limits/acc-1", `{"operation_id":"op-lim-2","expected_version":1,"limit":5,"unlimited":false,"reason":"stale"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale limit=%d %s", rec.Code, rec.Body.String())
	}
	// Admin requests list and decision.
	rec = doJSON(adminMux, "GET", "/api/v1/admin/self-service/requests?status=pending", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"request_id"`)) {
		t.Fatalf("admin requests=%d %s", rec.Code, rec.Body.String())
	}
	decideBody := `{"operation_id":"op-dec-1","expected_version":1,"decision":"one_time","reason":"approved","new_limit":0,"unlimited":false}`
	rec = doJSON(adminMux, "POST", "/api/v1/admin/self-service/requests/"+created.RequestID+"/decide", decideBody)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"grant_id"`)) {
		t.Fatalf("decide=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/self-service/requests/"+created.RequestID+"/decide", `{"operation_id":"op-dec-2","expected_version":1,"decision":"reject","reason":"no","new_limit":0,"unlimited":false}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicting decision=%d %s", rec.Code, rec.Body.String())
	}
	// Audit exists in DB.
	events, err := store.AuditEvents(ctx, "")
	if err != nil || len(events) < 2 {
		t.Fatalf("audit events=%v err=%v", events, err)
	}
}

func mustSelfService(t *testing.T, store *selfservice.Store, creator *httpProfileCreator) *selfservice.Service {
	t.Helper()
	service, err := selfservice.NewService(store, &httpProfileCounter{}, creator)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func jsonUnmarshal(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	return dec.Decode(dst)
}
