package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type exportStore interface {
	Profile(context.Context, string) (profiles.Profile, error)
	Confirmed(context.Context, string, string) (profiles.Profile, error)
}
type exportVerifier interface {
	VerifyExport(context.Context, string, string, string, uint64, []byte) error
}
type exporter interface {
	Export(context.Context, profiles.Profile) ([]byte, error)
}
type challenge struct {
	profile profiles.Profile
	caller  [32]byte
	expires time.Time
}

// RegisterExport runs behind the operator mTLS guard. No peer transport is
// available here. Each challenge is local to this process and consumed once.
func RegisterExport(mux *http.ServeMux, owner string, store exportStore, auth exportVerifier, gate exporter) {
	var mu sync.Mutex
	pending := map[string]challenge{}
	active := func(ctx context.Context, p profiles.Profile) bool {
		desired, e := store.Profile(ctx, p.ID)
		if e != nil || desired != p || p.OwnerID != owner || p.Revoked {
			return false
		}
		observed, e := store.Confirmed(ctx, owner, p.ID)
		return e == nil && observed == p
	}
	handle := func(issue bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			id := r.PathValue("id")
			if !validID(id) || r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.Header.Values("X-Avari-Owner")) != 1 {
				w.WriteHeader(400)
				return
			}
			if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
				w.WriteHeader(403)
				return
			}
			if r.Header.Get("X-Avari-Owner") != owner {
				w.WriteHeader(421)
				return
			}
			caller := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
			if issue {
				p, e := store.Profile(r.Context(), id)
				if errors.Is(e, profiles.ErrNotFound) {
					w.WriteHeader(404)
					return
				}
				if e != nil {
					w.WriteHeader(503)
					return
				}
				if p.ID != id || p.OwnerID != owner {
					w.WriteHeader(421)
					return
				}
				if !p.ValidConfirmed() || p.Revoked {
					w.WriteHeader(403)
					return
				}
				if !active(r.Context(), p) {
					w.WriteHeader(503)
					return
				}
				nonce := rand.Text()
				now := time.Now()
				mu.Lock()
				for key, c := range pending {
					if !now.Before(c.expires) {
						delete(pending, key)
					}
				}
				if len(pending) >= 256 {
					mu.Unlock()
					w.WriteHeader(429)
					return
				}
				pending[nonce] = challenge{p, caller, now.Add(30 * time.Second)}
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(struct {
					Nonce   string
					Version uint64
				}{nonce, p.Version})
				return
			}
			if r.Method != "GET" || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("X-Avari-Challenge")) != 1 {
				w.WriteHeader(403)
				return
			}
			nonce := r.Header.Get("X-Avari-Challenge")
			mu.Lock()
			c, ok := pending[nonce]
			delete(pending, nonce)
			mu.Unlock()
			raw, prefix := strings.CutPrefix(r.Header.Get("Authorization"), "Avari ")
			if !ok || !prefix || len(raw) > 90000 || c.profile.ID != id || c.caller != caller {
				w.WriteHeader(403)
				return
			}
			proof, err := base64.RawURLEncoding.DecodeString(raw)
			allowed := func() bool {
				return time.Now().Before(c.expires) && auth.VerifyExport(r.Context(), owner, id, nonce, c.profile.Version, proof) == nil
			}
			if err != nil || len(proof) == 0 || len(proof) > 65536 || !allowed() {
				w.WriteHeader(403)
				return
			}
			if !active(r.Context(), c.profile) {
				w.WriteHeader(503)
				return
			}
			data, err := gate.Export(r.Context(), c.profile)
			if err != nil || len(data) == 0 || len(data) > 12000 || !active(r.Context(), c.profile) {
				w.WriteHeader(503)
				return
			}
			if !allowed() {
				w.WriteHeader(403)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(data)
		}
	}
	mux.HandleFunc("POST /api/v1/profiles/{id}/config/challenge", handle(true))
	mux.HandleFunc("GET /api/v1/profiles/{id}/config", handle(false))
}
