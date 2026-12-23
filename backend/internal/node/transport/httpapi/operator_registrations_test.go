package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

func TestOperatorRegistrationListAndDecision(t *testing.T) {
	f, reg, _ := newRegistrationFixture(t)
	operatorAllowed := false
	fresh := false
	if err := httpapi.RegisterOperatorRegistrations(f.mux, f.auth, func(context.Context) error {
		if !fresh {
			return trust.ErrStale
		}
		return nil
	}, func(*http.Request) bool { return operatorAllowed }); err != nil {
		t.Fatal(err)
	}
	if w := f.register(t, "approve@lab.invalid", "approve strong pass 2026", "Approve Me"); w.Code != http.StatusAccepted {
		t.Fatalf("register approve: %d %s", w.Code, w.Body.String())
	}
	if w := f.register(t, "reject@lab.invalid", "reject strong pass 2026", "Reject Me"); w.Code != http.StatusAccepted {
		t.Fatalf("register reject: %d %s", w.Code, w.Body.String())
	}

	// Session/non-operator callers are rejected before mutation.
	if w := f.do(http.MethodGet, "/admin/v1/registrations", "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-operator list: %d %s", w.Code, w.Body.String())
	}
	operatorAllowed = true
	w := f.do(http.MethodGet, "/admin/v1/registrations", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("operator list: %d %s", w.Code, w.Body.String())
	}
	var list struct {
		Requests []map[string]any `json:"requests"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Requests) != 2 {
		t.Fatalf("operator requests: %+v", list.Requests)
	}
	for _, item := range list.Requests {
		if item["status"] != "New" || item["kind"] != "registration" || item["requested_role"] != "user" {
			t.Fatalf("unexpected request view: %+v", item)
		}
	}
	rawList := mustJSON(t, list.Requests)
	for _, secret := range []string{"approve strong pass", "reject strong pass", "$argon2id$"} {
		if strings.Contains(rawList, secret) {
			t.Fatalf("operator registration list leaked secret %q", secret)
		}
	}
	ids := map[string]string{}
	for _, item := range list.Requests {
		ids[item["username"].(string)] = item["id"].(string)
	}

	decide := func(id, body string) *httptest.ResponseRecorder {
		return f.do(http.MethodPost, "/admin/v1/registrations/"+id+"/decision", body, map[string]string{"Content-Type": "application/json"})
	}
	// Stale trust blocks both approve and reject without changing the account.
	fresh = false
	if resp := decide(ids["approve@lab.invalid"], `{"decision":"approve","actor":"telegram:1001"}`); resp.Code != http.StatusForbidden || !strings.Contains(resp.Body.String(), `"stale_trust"`) {
		t.Fatalf("stale approve: %d %s", resp.Code, resp.Body.String())
	}
	acc, err := f.store.FindByActor(context.Background(), ids["approve@lab.invalid"])
	if err != nil || acc.Status != "pending" {
		t.Fatalf("stale approve mutated account: %+v %v", acc, err)
	}
	fresh = true
	if resp := decide(ids["approve@lab.invalid"], `{"decision":"reject","actor":"telegram:1001"}`); resp.Code != http.StatusBadRequest {
		t.Fatalf("reject without reason: %d %s", resp.Code, resp.Body.String())
	}
	if resp := decide(ids["approve@lab.invalid"], `{"decision":"approve","role":"web-admin"}`); resp.Code != http.StatusBadRequest {
		t.Fatalf("unknown role field accepted: %d %s", resp.Code, resp.Body.String())
	}
	if resp := decide(ids["approve@lab.invalid"], `{"decision":"approve","actor":"bad actor"}`); resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid actor accepted: %d %s", resp.Code, resp.Body.String())
	}

	if resp := decide(ids["approve@lab.invalid"], `{"decision":"approve","actor":"telegram:1001"}`); resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"status":"Approved"`) || !strings.Contains(resp.Body.String(), `"decided_by":"telegram:1001"`) {
		t.Fatalf("approve: %d %s", resp.Code, resp.Body.String())
	}
	acc, err = f.store.FindByActor(context.Background(), ids["approve@lab.invalid"])
	if err != nil || acc.Status != "active" || acc.Role != "user" || acc.DecidedBy != "telegram:1001" {
		t.Fatalf("approved account: %+v %v", acc, err)
	}
	grants, err := reg.ListGrantV3(context.Background(), ids["approve@lab.invalid"], "")
	if err != nil || len(grants) == 0 {
		t.Fatalf("baseline grants after operator approve: %d %v", len(grants), err)
	}

	if resp := decide(ids["approve@lab.invalid"], `{"decision":"reject","reason":"late reject"}`); resp.Code != http.StatusConflict {
		t.Fatalf("opposite decision: %d %s", resp.Code, resp.Body.String())
	}
	if resp := decide(ids["reject@lab.invalid"], `{"decision":"reject","reason":"synthetic reject","actor":"telegram:1001"}`); resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"status":"Rejected"`) {
		t.Fatalf("reject: %d %s", resp.Code, resp.Body.String())
	}
	if resp := decide(ids["reject@lab.invalid"], `{"decision":"reject","reason":"synthetic reject","actor":"telegram:1001"}`); resp.Code != http.StatusOK {
		t.Fatalf("idempotent reject: %d %s", resp.Code, resp.Body.String())
	}
	if resp := decide("missing", `{"decision":"approve"}`); resp.Code != http.StatusNotFound {
		t.Fatalf("missing request: %d %s", resp.Code, resp.Body.String())
	}
	// Session cookies alone are not an operator credential.
	_, adminCookie, _ := f.login("admin", "correct horse battery staple")
	operatorAllowed = false
	if w := f.do(http.MethodGet, "/admin/v1/registrations", "", nil, adminCookie); w.Code != http.StatusForbidden {
		t.Fatalf("session cookie accepted on operator registration route: %d %s", w.Code, w.Body.String())
	}
}
