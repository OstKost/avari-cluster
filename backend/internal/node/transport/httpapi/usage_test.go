package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/usage"
	_ "modernc.org/sqlite"
)

type fakeV08Auth struct {
	principal string
	allow     map[string]bool
}

func (f *fakeV08Auth) AuthorizeV08(_ context.Context, _ *http.Request, action, _ string) (string, error) {
	if f.allow != nil && !f.allow[action] {
		return "", ErrV08Forbidden
	}
	return f.principal, nil
}

func newUsageMux(t *testing.T) (*http.ServeMux, *usage.Service) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "usage-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := usage.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := usage.NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := RegisterUsage(mux, service, &fakeV08Auth{principal: "acc-1", allow: map[string]bool{
		"self:usage:read": true, "usage:read": true, "usage:reconcile": true,
	}}); err != nil {
		t.Fatal(err)
	}
	return mux, service
}

func TestUsageRoutesPermissionsAndReads(t *testing.T) {
	mux, service := newUsageMux(t)
	ctx := context.Background()
	if _, err := service.Store().IngestBatch(ctx, "node-a", "b1", []usage.Sample{
		{SampleID: "s1", NodeID: "node-a", ServerID: "entry-a", AccountID: "acc-1", ProfileID: "p1", CredentialID: "c1", CredentialGeneration: 1, Protocol: usage.ProtocolAWG, CounterEpoch: 0, Seq: 1, IntervalStart: "2026-12-01T00:00:00Z", IntervalEnd: "2026-12-01T00:01:00Z", RxBytes: 10, TxBytes: 20, ReceivedAt: "2026-12-01T00:01:00Z"},
		{SampleID: "s2", NodeID: "node-a", ServerID: "entry-a", AccountID: "acc-2", ProfileID: "p2", CredentialID: "c2", CredentialGeneration: 1, Protocol: usage.ProtocolAWG, CounterEpoch: 0, Seq: 1, IntervalStart: "2026-12-01T00:00:00Z", IntervalEnd: "2026-12-01T00:01:00Z", RxBytes: 100, TxBytes: 200, ReceivedAt: "2026-12-01T00:01:00Z"},
	}); err != nil {
		t.Fatal(err)
	}
	// Own read returns only the caller's account.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/usage/periods/2026-12", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"traffic_bytes_rx":10`)) || bytes.Contains(rec.Body.Bytes(), []byte("100")) {
		t.Fatalf("own usage=%d %s", rec.Code, rec.Body.String())
	}
	// Admin read sees both accounts and requires usage:read.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/usage/periods/2026-12", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("acc-2")) {
		t.Fatalf("admin usage=%d %s", rec.Code, rec.Body.String())
	}
	// Invalid period rejected.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/usage/periods/2026-13", nil))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid period=%d %s", rec.Code, rec.Body.String())
	}
	// Reconcile requires action and version conflict maps to 409.
	body := `{"operation_id":"op-r1","expected_version":0,"adjustments":[{"account_id":"acc-1","delta_bytes":5,"reason":"verified"}]}`
	req := httptest.NewRequest("POST", "/api/v1/admin/usage/periods/2026-12/reconcile", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"adjustment_ids"`)) {
		t.Fatalf("reconcile=%d %s", rec.Code, rec.Body.String())
	}
	// Stale expected version.
	body = `{"operation_id":"op-r2","expected_version":0,"adjustments":[{"account_id":"acc-1","delta_bytes":5,"reason":"verified"}]}`
	req = httptest.NewRequest("POST", "/api/v1/admin/usage/periods/2026-12/reconcile", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale reconcile=%d %s", rec.Code, rec.Body.String())
	}
	// Forbidden action.
	mux2 := http.NewServeMux()
	if err := RegisterUsage(mux2, service, &fakeV08Auth{principal: "acc-1", allow: map[string]bool{}}); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	mux2.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/usage/periods/2026-12", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden usage=%d %s", rec.Code, rec.Body.String())
	}
}
