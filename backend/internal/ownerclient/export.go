// Package ownerclient retrieves a configuration directly from its trusted owner.
package ownerclient

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

type Registry interface {
	PeerID(context.Context, *x509.Certificate) (string, error)
}
type Client struct {
	Cluster, Owner, Address, ServerName string
	Registry                            Registry
	Roots                               *x509.CertPool
	Identity                            tls.Certificate
}

var id = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var ErrUnavailable = errors.New("owner export unavailable")
var ErrDenied = errors.New("owner export denied")
var ErrWrongOwner = errors.New("untrusted owner endpoint")

// Export checks the certificate chain and current membership before sending
// any HTTP request. Each step opens a fresh TLS connection to recheck membership.
func (c Client) Export(ctx context.Context, profile, grantID, grant string, key ed25519.PrivateKey) ([]byte, error) {
	if !id.MatchString(profile) || !id.MatchString(c.Owner) || c.Cluster == "" || c.ServerName == "" || c.Roots == nil || c.Registry == nil || grantID == "" || grant == "" || len(key) != ed25519.PrivateKeySize {
		return nil, ErrDenied
	}
	if _, _, err := net.SplitHostPort(c.Address); err != nil {
		return nil, ErrWrongOwner
	}
	endpoint := url.URL{Scheme: "https", Host: c.Address, Path: "/api/v1/profiles/" + profile + "/config"}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: c.Roots, ServerName: c.ServerName, Certificates: []tls.Certificate{c.Identity}, VerifyConnection: func(cs tls.ConnectionState) error {
		owner, e := c.Registry.PeerID(ctx, cs.PeerCertificates[0])
		if e != nil || owner != c.Owner {
			return ErrWrongOwner
		}
		return nil
	}}
	client := http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fetch := func(method, path, nonce, proof string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, method, path, nil)
		if e != nil {
			return nil, ErrWrongOwner
		}
		req.Header.Set("X-Avari-Owner", c.Owner)
		if proof != "" {
			req.Header.Set("X-Avari-Challenge", nonce)
			req.Header.Set("Authorization", "Avari "+proof)
		}
		res, e := client.Do(req)
		if errors.Is(e, ErrWrongOwner) {
			return nil, ErrWrongOwner
		}
		if e != nil {
			return nil, ErrUnavailable
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case 403:
			return nil, ErrDenied
		case 421:
			return nil, ErrWrongOwner
		case 200:
		default:
			return nil, ErrUnavailable
		}
		typ := "application/json"
		if proof != "" {
			typ = "application/octet-stream"
		}
		if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != typ {
			return nil, ErrUnavailable
		}
		data, e := io.ReadAll(io.LimitReader(res.Body, 12001))
		if e != nil || len(data) == 0 || len(data) > 12000 {
			return nil, ErrUnavailable
		}
		return data, nil
	}
	raw, e := fetch("POST", endpoint.String()+"/challenge", "", "")
	if e != nil {
		return nil, e
	}
	var ch struct {
		Nonce   string
		Version uint64
	}
	if json.Unmarshal(raw, &ch) != nil || !id.MatchString(ch.Nonce) || ch.Version == 0 {
		return nil, ErrUnavailable
	}
	const typ = "avari-command-v1"
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(typ))
	if e != nil {
		return nil, ErrDenied
	}
	payload, e := json.Marshal([]any{typ, c.Cluster, grantID, ch.Nonce, profile, c.Owner, "", ch.Version, "export"})
	if e != nil {
		return nil, ErrDenied
	}
	signed, e := signer.Sign(payload)
	if e != nil {
		return nil, ErrDenied
	}
	token, e := signed.CompactSerialize()
	if e != nil {
		return nil, ErrDenied
	}
	proof, e := json.Marshal([]string{grant, token})
	if e != nil || len(proof) > 65536 {
		return nil, ErrDenied
	}
	return fetch("GET", endpoint.String(), ch.Nonce, base64.RawURLEncoding.EncodeToString(proof))
}
