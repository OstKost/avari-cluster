package main

import (
	"crypto/tls"
	"crypto/x509"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOperatorPinnedLeaf(t *testing.T) {
	leaf := &x509.Certificate{Raw: []byte("operator"), NotAfter: time.Now().Add(time.Hour)}
	other := &x509.Certificate{Raw: []byte("other"), NotAfter: leaf.NotAfter}
	auth := operator{leaf}
	req := httptest.NewRequest("GET", "/admin/v1/audit/op", nil)
	verify := func(want bool) {
		t.Helper()
		err := auth.AuthorizeOperation(t.Context(), req, "op")
		if (err == nil) != want {
			t.Fatalf("allow=%v err=%v", want, err)
		}
	}
	verify(false)
	req.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}}
	verify(false)
	req.TLS.VerifiedChains = [][]*x509.Certificate{{leaf}}
	verify(true)
	req.TLS.PeerCertificates = []*x509.Certificate{other}
	req.TLS.VerifiedChains = [][]*x509.Certificate{{other}}
	verify(false)
	leaf.NotAfter = time.Now().Add(-time.Hour)
	req.TLS.PeerCertificates = []*x509.Certificate{leaf}
	req.TLS.VerifiedChains = [][]*x509.Certificate{{leaf}}
	verify(false)
}

func TestLabLoopbackOnly(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:443", "[::]:443", "localhost:443", "127.0.0.1:0", "[::1%lo]:443"} {
		if local(addr) {
			t.Fatalf("accepted %q", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443"} {
		if !local(addr) {
			t.Fatalf("rejected %q", addr)
		}
	}
}
