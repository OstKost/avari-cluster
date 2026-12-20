package httpapi_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
)

type exportFixture struct {
	calls       atomic.Int32
	blocked     atomic.Bool
	blockOnRead bool
}

func (f *exportFixture) Profile(context.Context, string) (profiles.Profile, error) {
	return profiles.Profile{ID: "p", OwnerID: "b", Version: 1, Protocol: "awg", Blocked: f.blocked.Load()}, nil
}
func (f *exportFixture) Confirmed(ctx context.Context, owner, id string) (profiles.Profile, error) {
	return f.Profile(ctx, id)
}
func (f *exportFixture) VerifyExport(context.Context, string, string, string, uint64, []byte) error {
	return nil
}
func (f *exportFixture) Export(context.Context, profiles.Profile) ([]byte, error) {
	f.calls.Add(1)
	if f.blockOnRead {
		f.blocked.Store(true)
	}
	return []byte("fixture"), nil
}

func TestExportChallengeConsumption(t *testing.T) {
	for _, block := range []bool{false, true} {
		f := &exportFixture{blockOnRead: block}
		mux := http.NewServeMux()
		httpapi.RegisterExport(mux, "b", f, f, f)
		const path = "/api/v1/profiles/p/config"
		call := func(method, path, nonce, cert string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, "https://localhost"+path, nil)
			leaf := &x509.Certificate{Raw: []byte(cert)}
			r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}, VerifiedChains: [][]*x509.Certificate{{leaf}}}
			r.Header.Set("X-Avari-Owner", "b")
			if nonce != "" {
				r.Header.Set("X-Avari-Challenge", nonce)
				r.Header.Set("Authorization", "Avari e30")
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			return w
		}
		challenge := func() string {
			var c struct{ Nonce string }
			if json.Unmarshal(call("POST", path+"/challenge", "", "client").Body.Bytes(), &c) != nil || c.Nonce == "" {
				t.Fatal("missing challenge")
			}
			return c.Nonce
		}
		if call("GET", path, challenge(), "other").Code != 403 {
			t.Fatal("client mismatch")
		}
		nonce := challenge()
		results := make(chan *httptest.ResponseRecorder, 8)
		for range cap(results) {
			go func() { results <- call("GET", path, nonce, "client") }()
		}
		codes := map[int]int{}
		for range cap(results) {
			w := <-results
			if w.Code != 200 && w.Body.Len() != 0 {
				t.Fatal("disclosed data on error")
			}
			codes[w.Code]++
		}
		expected := 200
		if block {
			expected = 503
		}
		if codes[expected] != 1 || codes[403] != 7 || f.calls.Load() != 1 {
			t.Fatal(codes, f.calls.Load())
		}
	}
}
