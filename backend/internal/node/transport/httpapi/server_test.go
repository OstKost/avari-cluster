package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
)

type commandAuth struct{ allowed bool }

func (a *commandAuth) Verify(_ context.Context, cmd profiles.Command, envelope []byte) error {
	if !a.allowed || string(envelope) != "signed:"+cmd.OperationID {
		return errors.New("denied")
	}
	return nil
}

type readAuth struct{ allowed bool }

func (a *readAuth) AuthorizeOperation(_ context.Context, _ *http.Request, _ string) error {
	if !a.allowed {
		return errors.New("denied")
	}
	return nil
}

func TestSignedProfileRequestAndAuthorizedStatus(t *testing.T) {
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
	body := `{"operation_id":"op-1","profile_id":"p-1","owner_id":"node-b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusAccepted || w.Header().Get("Location") != "/api/v1/operations/op-1" {
			t.Fatalf("post=%d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/operations/op-1", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"AcceptedLocally"`) {
		t.Fatalf("get=%d %s", w.Code, w.Body.String())
	}
	read.allowed = false
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/operations/op-1", nil))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "AcceptedLocally") {
		t.Fatalf("unauthorized get=%d %s", w.Code, w.Body.String())
	}
	cmdAuth.allowed = false
	req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unauthorized retry=%d %s", w.Code, w.Body.String())
	}
}

func TestCreateProfileRejectsDisabledVLESS(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("node-a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, &readAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []string{"VLESS + REALITY", "vless+reality", "vless"} {
		body := `{"operation_id":"op-vless","profile_id":"p-vless","owner_id":"node-b","protocol":"` + protocol + `","envelope":"c2lnbmVkOm9wLXZsZXNz"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("protocol %q status=%d %s", protocol, w.Code, w.Body.String())
		}
	}
	if _, err := store.Get(context.Background(), "op-vless"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("disabled VLESS profile was accepted: %v", err)
	}
}

func TestRejectsMalformedAndOversizedRequests(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, &readAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"unknown":true}`, `{} {}`, `{"operation_id":"../bad"}`, string(bytes.Repeat([]byte("x"), 100000))} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code < 400 || w.Code >= 500 {
			t.Fatalf("invalid status=%d", w.Code)
		}
	}
}

func TestOperationConflictAndRevokeRequest(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("node-a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, &readAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	base := `{"operation_id":"op-1","profile_id":"p-1","owner_id":"node-b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`
	if w := post(base); w.Code != http.StatusAccepted {
		t.Fatalf("create=%d %s", w.Code, w.Body.String())
	}
	if w := post(strings.Replace(base, `"p-1"`, `"p-2"`, 1)); w.Code != http.StatusConflict {
		t.Fatalf("conflict=%d %s", w.Code, w.Body.String())
	}
	body := `{"operation_id":"op-2","owner_id":"node-b","expected_version":1,"envelope":"c2lnbmVkOm9wLTI="}`
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/profiles/p-1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("revoke=%d %s", w.Code, w.Body.String())
	}
	op, err := store.Get(context.Background(), "op-2")
	if err != nil || op.Command.Kind != profiles.Revoke || op.Command.ExpectedVersion != 1 || op.Status != storage.AcceptedLocally {
		t.Fatalf("operation=%+v err=%v", op, err)
	}
	{
		body := `{"operation_id":"op-3","owner_id":"node-b","expected_version":1,"envelope":"c2lnbmVkOm9wLTM="}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p-1/rotate", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusAccepted {
			t.Fatalf("rotate=%d %s", w.Code, w.Body.String())
		}
		op, err := store.Get(context.Background(), "op-3")
		if err != nil || op.Command.Kind != "rotate" || op.Command.ExpectedVersion != 1 || op.Status != storage.AcceptedLocally {
			t.Fatalf("operation=%+v err=%v", op, err)
		}
	}
}

func TestHandlerRequiresIndependentReadAuthorization(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := httpapi.New(service, store, nil); err == nil {
		t.Fatal("expected missing read authorizer error")
	}
}

func TestHTTPServerEndToEnd(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, &readAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	body := `{"operation_id":"op-1","profile_id":"p-1","owner_id":"node-b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`
	res, err := server.Client().Post(server.URL+"/api/v1/profiles", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("post=%d", res.StatusCode)
	}
	res, err = server.Client().Get(server.URL + "/api/v1/operations/op-1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get=%d", res.StatusCode)
	}
	var got struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "AcceptedLocally" {
		t.Fatalf("status=%s", got.Status)
	}
}

func TestRejectsAmbiguousJSONFieldNames(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service, err := commands.New("a", store, &commandAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpapi.New(service, store, &readAuth{allowed: true})
	if err != nil {
		t.Fatal(err)
	}
	bodies := []string{
		`{"operation_id":"wrong","operation_id":"op-1","profile_id":"p-1","owner_id":"b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`,
		`{"OPERATION_ID":"op-1","profile_id":"p-1","owner_id":"b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE="}`,
		`{"operation_id":"op-1","profile_id":"p-1","owner_id":"b","protocol":"awg","envelope":"c2lnbmVkOm9wLTE=","envelope":"c2lnbmVkOm9wLTE="}`,
	}
	for _, body := range bodies {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("ambiguous request status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if _, err := store.Get(context.Background(), "op-1"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("ambiguous request persisted: %v", err)
	}
}
