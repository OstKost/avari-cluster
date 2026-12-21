package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/billing"
	_ "modernc.org/sqlite"
)

type httpPeriodSource struct {
	inputs billing.PeriodInputs
}

func (h *httpPeriodSource) BillingInputs(context.Context, string) (billing.PeriodInputs, error) {
	return h.inputs, nil
}

func newBillingHTTP(t *testing.T) (*http.ServeMux, *billing.Service, *http.ServeMux) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "billing-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	store, err := billing.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := billing.NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	selfMux := http.NewServeMux()
	if err := RegisterBilling(selfMux, service, &fakeV08Auth{principal: "acc-1", allow: map[string]bool{
		"self:billing:read": true,
	}}); err != nil {
		t.Fatal(err)
	}
	adminMux := http.NewServeMux()
	if err := RegisterBilling(adminMux, service, &fakeV08Auth{principal: "admin-1", allow: map[string]bool{
		"billing:read": true, "billing:expense:write": true, "billing:adjust": true, "billing:close": true,
	}}); err != nil {
		t.Fatal(err)
	}
	return selfMux, service, adminMux
}

func doJSON(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestBillingHTTPUserAndAdminFlows(t *testing.T) {
	ctx := context.Background()
	selfMux, service, adminMux := newBillingHTTP(t)
	if _, _, err := service.RegisterTopUp(ctx, "op-topup-1", "admin", billing.TopUpRequest{
		AccountID: "acc-1", AmountMinor: 10000, PaidAt: "2026-12-20T10:00:00Z",
		PaymentMethod: "card", ExternalReference: "ext-1",
	}); err != nil {
		t.Fatal(err)
	}
	// User reads own balance/ledger and cannot use admin routes through self auth.
	rec := doJSON(selfMux, "GET", "/api/v1/billing/balance", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"balance_minor":10000`)) {
		t.Fatalf("balance=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(selfMux, "GET", "/api/v1/billing/ledger", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"op-topup-1"`)) {
		t.Fatalf("ledger=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(selfMux, "GET", "/api/v1/billing/recommendation", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"account_id":"acc-1"`)) {
		t.Fatalf("recommendation=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(selfMux, "POST", "/api/v1/admin/billing/topups", `{}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("self admin forbidden=%d %s", rec.Code, rec.Body.String())
	}

	// Admin creates and updates an expense with idempotency and optimistic version.
	expenseBody := `{"operation_id":"op-exp-1","expense":{"expense_id":"s1","purpose":"server","contour":"shared","original_amount_minor":100000,"original_currency":"RUB","fx_rate_micros":1000000,"period_start":"2026-12-01","period_end":"2026-12-31","status":"active"}}`
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/expenses", expenseBody)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"amount_traffic_minor":100000`)) {
		t.Fatalf("create expense=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/expenses", expenseBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat expense=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "PATCH", "/api/v1/admin/billing/expenses/s1", `{"operation_id":"op-exp-2","expected_version":1,"purpose":"server updated"}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"version":2`)) {
		t.Fatalf("patch expense=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "PATCH", "/api/v1/admin/billing/expenses/s1", `{"operation_id":"op-exp-3","expected_version":1,"purpose":"stale"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale patch=%d %s", rec.Code, rec.Body.String())
	}
	// Admin top-up and adjustment.
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/topups", `{"operation_id":"op-topup-2","account_id":"acc-2","amount_minor":5000,"paid_at":"2026-12-20T10:00:00Z","payment_method":"cash","external_reference":"ext-2","note":"verified"}`)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"kind":"topup"`)) {
		t.Fatalf("admin topup=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/adjustments", `{"operation_id":"op-adj-1","account_id":"acc-1","period_id":"2026-12","amount_minor":-500,"reason":"correction"}`)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"kind":"adjustment"`)) {
		t.Fatalf("admin adjustment=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "GET", "/api/v1/admin/billing/ledger?account_id=acc-1", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"op-adj-1"`)) {
		t.Fatalf("admin ledger=%d %s", rec.Code, rec.Body.String())
	}
	// Preview and close, including incomplete blocking.
	src := &httpPeriodSource{inputs: billing.PeriodInputs{
		Payers:   []billing.Payer{{AccountID: "acc-1", ProfilesMicros: 1_000_000, TrafficBytes: 10}},
		Complete: true,
	}}
	service.SetPeriodSource(src)
	rec = doJSON(adminMux, "GET", "/api/v1/admin/billing/periods/2026-12/preview", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"budget_minor":150000`)) {
		t.Fatalf("preview=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/periods/2026-12/close", `{"operation_id":"op-close-1","expected_version":0,"confirm":true}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"budget_minor":150000`)) {
		t.Fatalf("close=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/periods/2026-12/close", `{"operation_id":"op-close-1","expected_version":0,"confirm":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat close=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "GET", "/api/v1/admin/billing/fund", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"balance_minor"`)) {
		t.Fatalf("fund=%d %s", rec.Code, rec.Body.String())
	}
	// Statement for the closed period is visible to the user.
	rec = doJSON(selfMux, "GET", "/api/v1/billing/statements/2026-12", "")
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"charge_minor"`)) {
		t.Fatalf("statement=%d %s", rec.Code, rec.Body.String())
	}
	// Incomplete period blocks close with 409 period_incomplete.
	src.inputs.Complete = false
	e2 := `{"operation_id":"op-exp-next","expense":{"expense_id":"s2","purpose":"next","contour":"shared","original_amount_minor":100000,"original_currency":"RUB","fx_rate_micros":1000000,"period_start":"2027-01-01","period_end":"2027-01-31","status":"active"}}`
	if rec := doJSON(adminMux, "POST", "/api/v1/admin/billing/expenses", e2); rec.Code != http.StatusCreated {
		t.Fatalf("next expense=%d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/periods/2027-01/close", `{"operation_id":"op-close-next","expected_version":0,"confirm":true}`)
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte(`period_incomplete`)) {
		t.Fatalf("incomplete close=%d %s", rec.Code, rec.Body.String())
	}
	// Unknown JSON fields and bad auth map explicitly.
	rec = doJSON(adminMux, "POST", "/api/v1/admin/billing/topups", `{"operation_id":"x","account_id":"a","amount_minor":1,"paid_at":"t","payment_method":"m","external_reference":"r","unknown":1}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field=%d %s", rec.Code, rec.Body.String())
	}
	badMux := http.NewServeMux()
	if err := RegisterBilling(badMux, service, &fakeV08Auth{principal: "x", allow: map[string]bool{}}); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(badMux, "GET", "/api/v1/billing/balance", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden=%d %s", rec.Code, rec.Body.String())
	}
}
