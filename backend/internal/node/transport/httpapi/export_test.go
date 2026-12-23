package httpapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/httpapi"
)

type exportFixture struct {
	denyAfterRead bool
	calls         atomic.Int32
	revoked       atomic.Bool
	blocked       atomic.Bool
	revokeOnRead  bool
}

func (f *exportFixture) Profile(context.Context, string) (profiles.Profile, error) {
	return profiles.Profile{ID: "p", OwnerID: "b", Version: 1, Protocol: "awg", Revoked: f.revoked.Load(), Blocked: f.blocked.Load()}, nil
}
func (f *exportFixture) Confirmed(ctx context.Context, owner, id string) (profiles.Profile, error) {
	return f.Profile(ctx, id)
}
func (f *exportFixture) VerifyExport(context.Context, string, string, string, uint64, []byte) error {
	if f.denyAfterRead && f.calls.Load() > 0 {
		return errors.New("grant revoked")
	}
	return nil
}
func (f *exportFixture) Export(context.Context, profiles.Profile) ([]byte, error) {
	f.calls.Add(1)
	if f.revokeOnRead {
		f.revoked.Store(true)
	}
	return []byte("fixture"), nil
}

func TestExportChallengeConsumption(t *testing.T) {
	for _, block := range []bool{false, true} {
		f := &exportFixture{revokeOnRead: block}
		mux := http.NewServeMux()
		httpapi.RegisterExport(mux, "b", f, f, f, nil)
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
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Error("missing no-store")
			}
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

func TestExportMutualTLSAndGrantRecheck(t *testing.T) {
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	check(err)
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	check(err)
	leaf, err := x509.ParseCertificate(raw)
	check(err)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	f := &exportFixture{denyAfterRead: true}
	mux := http.NewServeMux()
	httpapi.RegisterExport(mux, "b", f, f, f, nil)
	s := httptest.NewUnstartedServer(mux)
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	s.StartTLS()
	defer s.Close()
	client := s.Client()
	client.Transport.(*http.Transport).TLSClientConfig.Certificates = []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}
	const path = "/api/v1/profiles/p/config"
	call := func(method, url, owner, nonce string, code int) []byte {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, s.URL+url, nil)
		check(err)
		r.Header.Set("X-Avari-Owner", owner)
		if nonce != "" {
			r.Header.Set("X-Avari-Challenge", nonce)
			r.Header.Set("Authorization", "Avari e30")
		}
		res, err := client.Do(r)
		check(err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		check(err)
		if res.StatusCode != code || res.Header.Get("Cache-Control") != "no-store" || code != 200 && len(data) > 0 {
			t.Fatalf("status %d size %d", res.StatusCode, len(data))
		}
		return data
	}
	call("POST", path+"/challenge", "other", "", 421)
	var ch struct {
		Nonce   string
		Version uint64
	}
	check(json.Unmarshal(call("POST", path+"/challenge", "b", "", 200), &ch))
	if ch.Version != 1 || ch.Nonce == "" {
		t.Fatal("invalid challenge")
	}
	for range 2 {
		call("GET", path, "b", ch.Nonce, 403)
	}
	if f.calls.Load() != 1 {
		t.Fatal("expected exactly one runtime read")
	}
}

func TestExportBlockedProfileChallengeRejected(t *testing.T) {
	f := &exportFixture{}
	f.blocked.Store(true)
	mux := http.NewServeMux()
	httpapi.RegisterExport(mux, "b", f, f, f, nil)
	r := httptest.NewRequest(http.MethodPost, "https://localhost/api/v1/profiles/p/config/challenge", nil)
	leaf := &x509.Certificate{Raw: []byte("client")}
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}, VerifiedChains: [][]*x509.Certificate{{leaf}}}
	r.Header.Set("X-Avari-Owner", "b")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || f.calls.Load() != 0 {
		t.Fatalf("blocked profile export challenge: %d %d", w.Code, f.calls.Load())
	}
}
