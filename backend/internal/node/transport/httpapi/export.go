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

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/session"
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
	profile      profiles.Profile
	caller       [32]byte
	expires      time.Time
	sessionActor string
}

type profileUserReader interface {
	ProfileUserID(context.Context, string) (string, error)
}

// RegisterExport runs behind the operator mTLS guard. When an AuthService is
// supplied, Web Admin/Web ЛК/TMA sessions may also request a direct Owner
// export with the same no-store/single-use challenge and ownership checks.
func RegisterExport(mux *http.ServeMux, owner string, store exportStore, auth exportVerifier, gate exporter, sessions ...*AuthService) {
	var sess *AuthService
	if len(sessions) > 0 {
		sess = sessions[0]
	}
	var mu sync.Mutex
	pending := map[string]challenge{}
	active := func(ctx context.Context, p profiles.Profile) bool {
		desired, e := store.Profile(ctx, p.ID)
		if e != nil || desired != p || p.OwnerID != owner || p.Revoked || p.Blocked {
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
			operatorTLS := r.TLS != nil && len(r.TLS.VerifiedChains) > 0 && len(r.TLS.PeerCertificates) > 0
			var sessionActor, sessionRole string
			var caller [32]byte
			if operatorTLS {
				caller = sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
			} else if sess != nil {
				var s session.Session
				var ok bool
				if issue {
					s, _, ok = sess.AuthorizeSession(w, r, true)
				} else {
					s, _, ok = sess.AuthorizeSession(w, r, false)
				}
				if !ok {
					return
				}
				sessionActor, sessionRole = s.ActorID, s.Role
				caller = sha256.Sum256([]byte("session:" + s.ActorID))
			} else {
				w.WriteHeader(403)
				return
			}
			if !operatorTLS && !adminRole(sessionRole) && sess.Registry != nil {
				ok, err := sess.Registry.HasActiveGrantForRole(r.Context(), sessionActor, sessionRole, "self:profile:export", sess.now())
				if err != nil || !ok {
					w.WriteHeader(403)
					return
				}
			}
			if r.Header.Get("X-Avari-Owner") != owner {
				w.WriteHeader(421)
				return
			}
			allowedProfile := func(p profiles.Profile) bool {
				if operatorTLS || sessionRole == "web-admin" || sessionRole == "desktop-admin" {
					return true
				}
				reader, ok := store.(profileUserReader)
				if !ok {
					return false
				}
				uid, err := reader.ProfileUserID(r.Context(), p.ID)
				return err == nil && uid != "" && uid == sessionActor
			}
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
				if !p.ValidConfirmed() || p.Revoked || p.Blocked {
					w.WriteHeader(403)
					return
				}
				if !active(r.Context(), p) || !allowedProfile(p) {
					w.WriteHeader(403)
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
				pending[nonce] = challenge{profile: p, caller: caller, expires: now.Add(30 * time.Second), sessionActor: sessionActor}
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(struct {
					Nonce   string
					Version uint64
				}{nonce, p.Version})
				return
			}
			if r.Method != "GET" || len(r.Header.Values("X-Avari-Challenge")) != 1 {
				w.WriteHeader(403)
				return
			}
			if operatorTLS && len(r.Header.Values("Authorization")) != 1 {
				w.WriteHeader(403)
				return
			}
			nonce := r.Header.Get("X-Avari-Challenge")
			mu.Lock()
			c, ok := pending[nonce]
			delete(pending, nonce)
			mu.Unlock()
			if !ok || c.profile.ID != id || c.caller != caller || c.sessionActor != sessionActor {
				w.WriteHeader(403)
				return
			}
			var proof []byte
			allowed := func() bool { return time.Now().Before(c.expires) }
			if operatorTLS {
				raw, prefix := strings.CutPrefix(r.Header.Get("Authorization"), "Avari ")
				if !prefix || len(raw) > 90000 {
					w.WriteHeader(403)
					return
				}
				var err error
				proof, err = base64.RawURLEncoding.DecodeString(raw)
				allowed = func() bool {
					return time.Now().Before(c.expires) && auth.VerifyExport(r.Context(), owner, id, nonce, c.profile.Version, proof) == nil
				}
				if err != nil || len(proof) == 0 || len(proof) > 65536 || !allowed() {
					w.WriteHeader(403)
					return
				}
			}
			if !allowedProfile(c.profile) {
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
