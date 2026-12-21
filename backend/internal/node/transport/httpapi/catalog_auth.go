package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// RegisterSignedUserReads is mounted behind the pinned operator mTLS guard.
func RegisterSignedUserReads(mux *http.ServeMux, users *catalog.Catalog, node string, v *trust.Verifier, sessions ...*AuthService) error {
	var sess *AuthService
	if len(sessions) > 0 {
		sess = sessions[0]
	}
	if node == "" || v == nil {
		return trust.ErrUnauthorized
	}
	type ticket struct {
		caller  [32]byte
		expires time.Time
	}
	var mu sync.Mutex
	pending := map[string]ticket{}
	caller := func(r *http.Request) ([32]byte, bool) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
			return [32]byte{}, false
		}
		return sha256.Sum256(r.TLS.PeerCertificates[0].Raw), true
	}
	err := RegisterUserReads(mux, users, func(r *http.Request) (catalog.ReadScope, error) {
		var denied catalog.ReadScope
		who, ok := caller(r)
		if !ok || r.Method != "GET" || r.ContentLength != 0 || len(r.Header.Values("Authorization")) != 1 {
			if sess != nil && r.Method == "GET" && r.ContentLength == 0 && len(r.Header.Values("Authorization")) == 0 {
				if s, err := sess.RequestSession(r); err == nil && (s.Role == "web-admin" || s.Role == "desktop-admin") {
					return users.SessionScope(r.Context())
				}
			}
			return denied, trust.ErrUnauthorized
		}
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Avari ")
		if !ok || len(raw) > 87382 {
			return denied, trust.ErrUnauthorized
		}
		data, err := base64.RawURLEncoding.Strict().DecodeString(raw)
		var envelope []string
		if err != nil || json.Unmarshal(data, &envelope) != nil || len(envelope) != 3 {
			return denied, trust.ErrUnauthorized
		}
		nonce := envelope[0]
		mu.Lock()
		t, found := pending[nonce]
		if found && t.caller == who {
			delete(pending, nonce)
		}
		mu.Unlock()
		if !found || t.caller != who || !time.Now().Before(t.expires) {
			return denied, trust.ErrUnauthorized
		}
		permit, err := v.VerifyCatalogRead(node, nonce, r.URL.RequestURI(), r.PathValue("id"), envelope[1], envelope[2])
		if err != nil {
			return denied, err
		}
		return catalog.SignedScope(permit), nil
	})
	if err != nil {
		return err
	}
	mux.HandleFunc("POST /api/v1/users/challenge", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		who, ok := caller(r)
		if !ok {
			w.WriteHeader(403)
			return
		}
		if r.ContentLength != 0 || r.URL.RawQuery != "" {
			w.WriteHeader(400)
			return
		}
		nonce := rand.Text()
		now := time.Now()
		mu.Lock()
		for k, t := range pending {
			if !now.Before(t.expires) {
				delete(pending, k)
			}
		}
		if len(pending) >= 256 {
			mu.Unlock()
			w.WriteHeader(429)
			return
		}
		pending[nonce] = ticket{who, now.Add(30 * time.Second)}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"nonce": nonce, "node_id": node})
	})
	return nil
}
