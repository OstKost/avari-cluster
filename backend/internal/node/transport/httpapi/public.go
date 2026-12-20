package httpapi

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type Endpoint struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type Directory struct {
	Cluster string     `json:"cluster"`
	Version uint64     `json:"version"`
	Expires int64      `json:"expires"`
	Nodes   []Endpoint `json:"nodes"`
}

// DirectoryStore atomically accepts a newer version or an exact replay.
type DirectoryStore interface {
	AcceptDirectory(cluster string, version uint64, digest [32]byte) (bool, error)
}

// PublicDirectory caches only verified public addresses. The pinned key and
// cluster come from the operator, never from a discovery response.
type PublicDirectory struct {
	store   DirectoryStore
	cluster string
	key     ed25519.PublicKey
	now     func() time.Time
	mu      sync.RWMutex
	version uint64
	expires int64
	body    []byte
}

func NewDirectory(cluster string, key ed25519.PublicKey, store DirectoryStore) *PublicDirectory {
	return &PublicDirectory{store: store, cluster: cluster, key: bytes.Clone(key), now: time.Now}
}

var errDirectory = errors.New("invalid or stale discovery directory")

func (p *PublicDirectory) Publish(d Directory, sig []byte) error {
	if p.store == nil || p.cluster == "" || d.Cluster != p.cluster || len(p.key) != ed25519.PublicKeySize || d.Version == 0 || len(d.Nodes) == 0 {
		return errDirectory
	}
	seen := map[string]bool{}
	for _, n := range d.Nodes {
		u, err := url.Parse(n.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || n.URL != "https://"+u.Host || n.ID == "" || seen[n.ID] {
			return errDirectory
		}
		seen[n.ID] = true
	}
	data, err := json.Marshal(d)
	if err != nil || !ed25519.Verify(p.key, append([]byte("avari.discovery.v1\x00"), data...), sig) {
		return errDirectory
	}
	body, err := json.Marshal(struct {
		Payload   []byte `json:"payload"`
		Signature []byte `json:"signature"`
	}{data, sig})
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if d.Expires <= p.now().Unix() || d.Version < p.version || (d.Version == p.version && !bytes.Equal(body, p.body)) {
		return errDirectory
	}
	ok, err := p.store.AcceptDirectory(d.Cluster, d.Version, sha256.Sum256(body))
	if err != nil {
		return err
	}
	if !ok {
		return errDirectory
	}
	p.body, p.version, p.expires = body, d.Version, d.Expires
	return nil
}

func (p *PublicDirectory) Register(mux *http.ServeMux, nodeID string) {
	mux.HandleFunc("GET /api/v1/node", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"node_id": nodeID})
	})
	mux.HandleFunc("GET /api/v1/discovery", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.RLock()
		body, expires := p.body, p.expires
		p.mu.RUnlock()
		w.Header().Set("Cache-Control", "no-store")
		if len(body) == 0 || expires <= p.now().Unix() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
}
