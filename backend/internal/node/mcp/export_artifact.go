package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const (
	// ExportArtifactTTL is the short process-local lifetime of an exported
	// configuration artifact awaiting one-time delivery.
	ExportArtifactTTL = 5 * time.Minute
	// ExportArtifactMaxEntries bounds the in-memory artifact store.
	ExportArtifactMaxEntries = 64
	// ExportArtifactMaxConfig is the maximum configuration file size accepted
	// for delivery (bytes).
	ExportArtifactMaxConfig = 12000
	// ExportArtifactMaxQR is the maximum QR PNG size accepted (bytes).
	ExportArtifactMaxQR = 64 << 10
)

var ErrExportArtifactInvalid = errors.New("invalid export artifact")

// ExportArtifactMeta is the safe metadata of an export artifact. It never
// contains configuration bytes, QR bytes, keys or connection links.
type ExportArtifactMeta struct {
	ID          string
	ActorID     string
	ProfileID   string
	Filename    string
	Size        int
	SHA256      string
	QRAvailable bool
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ExportArtifact is a one-time deliverable export artifact. Config and QRPNG
// are cleared from the store on consumption or expiry.
type ExportArtifact struct {
	ExportArtifactMeta
	Config []byte
	QRPNG  []byte
}

// ExportArtifactInput is the validated input to create a process-local
// export artifact. Config and QRPNG are copied into the store.
type ExportArtifactInput struct {
	ActorID   string
	ProfileID string
	Filename  string
	Config    []byte
	QRPNG     []byte
	Now       time.Time
}

type storedExportArtifact struct {
	meta   ExportArtifactMeta
	config []byte
	qr     []byte
}

// ExportArtifactStore is an in-memory, process-local, TTL-bounded store for
// one-time configuration/QR export artifacts. Artifacts are never persisted to
// SQLite, disk or logs.
type ExportArtifactStore struct {
	mu      sync.Mutex
	ttl     time.Duration
	max     int
	entries map[string]*storedExportArtifact
	order   []string
}

// NewExportArtifactStore creates an artifact store. Zero/negative ttl or max
// use the package defaults (5 minutes / 64 entries).
func NewExportArtifactStore(ttl time.Duration, max int) *ExportArtifactStore {
	if ttl <= 0 {
		ttl = ExportArtifactTTL
	}
	if max <= 0 {
		max = ExportArtifactMaxEntries
	}
	return &ExportArtifactStore{
		ttl: ttl, max: max, entries: map[string]*storedExportArtifact{},
	}
}

func validArtifactID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func validArtifactFilename(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return name != "." && name != ".."
}

func zeroBytes(data []byte) {
	for i := range data {
		data[i] = 0
	}
}

func (s *ExportArtifactStore) pruneLocked(now time.Time) {
	if len(s.order) == 0 {
		return
	}
	kept := s.order[:0]
	for _, id := range s.order {
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		if !now.Before(entry.meta.ExpiresAt) {
			zeroBytes(entry.config)
			zeroBytes(entry.qr)
			delete(s.entries, id)
			continue
		}
		kept = append(kept, id)
	}
	for i := len(kept); i < len(s.order); i++ {
		s.order[i] = ""
	}
	s.order = kept
}

func (s *ExportArtifactStore) evictOldestLocked() {
	if len(s.order) == 0 {
		return
	}
	id := s.order[0]
	s.order = s.order[1:]
	if entry, ok := s.entries[id]; ok {
		zeroBytes(entry.config)
		zeroBytes(entry.qr)
		delete(s.entries, id)
	}
}

// Put stores a configuration artifact bound to actor and profile. The
// returned metadata is safe to return to callers and audit.
func (s *ExportArtifactStore) Put(in ExportArtifactInput) (ExportArtifactMeta, error) {
	if s == nil || in.ActorID == "" || len(in.ActorID) > 128 || !validArtifactID(in.ProfileID) ||
		!validArtifactFilename(in.Filename) || len(in.Config) == 0 || len(in.Config) > ExportArtifactMaxConfig ||
		len(in.QRPNG) > ExportArtifactMaxQR {
		return ExportArtifactMeta{}, ErrExportArtifactInvalid
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	sum := sha256.Sum256(in.Config)
	meta := ExportArtifactMeta{
		ActorID: in.ActorID, ProfileID: in.ProfileID, Filename: in.Filename,
		Size: len(in.Config), SHA256: hex.EncodeToString(sum[:]),
		QRAvailable: len(in.QRPNG) > 0, CreatedAt: now, ExpiresAt: now.Add(s.ttl),
	}
	rawID := make([]byte, 24)
	if _, err := rand.Read(rawID); err != nil {
		return ExportArtifactMeta{}, err
	}
	id := "exp-" + base64.RawURLEncoding.EncodeToString(rawID)
	meta.ID = id

	entry := &storedExportArtifact{
		meta:   meta,
		config: append([]byte(nil), in.Config...),
		qr:     append([]byte(nil), in.QRPNG...),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	for {
		if _, exists := s.entries[id]; !exists {
			break
		}
		if _, err := rand.Read(rawID); err != nil {
			return ExportArtifactMeta{}, err
		}
		id = "exp-" + base64.RawURLEncoding.EncodeToString(rawID)
		entry.meta.ID = id
	}
	for len(s.entries) >= s.max {
		s.evictOldestLocked()
	}
	s.entries[id] = entry
	s.order = append(s.order, id)
	return meta, nil
}

// List returns safe metadata for the actor's ready, unexpired artifacts.
func (s *ExportArtifactStore) List(actorID string, now time.Time) []ExportArtifactMeta {
	out := []ExportArtifactMeta{}
	if s == nil || actorID == "" {
		return out
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	for _, id := range s.order {
		entry, ok := s.entries[id]
		if !ok || entry.meta.ActorID != actorID {
			continue
		}
		if !now.Before(entry.meta.ExpiresAt) {
			continue
		}
		out = append(out, entry.meta)
	}
	return out
}

// Consume removes and returns the actor's artifact exactly once. Foreign,
// missing, expired or already consumed artifacts return false without
// consuming another actor's artifact. Stored bytes are zeroed after copying.
func (s *ExportArtifactStore) Consume(actorID, id string, now time.Time) (ExportArtifact, bool) {
	if s == nil || actorID == "" || !validArtifactID(id) {
		return ExportArtifact{}, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	entry, ok := s.entries[id]
	if !ok || entry.meta.ActorID != actorID || !now.Before(entry.meta.ExpiresAt) {
		return ExportArtifact{}, false
	}
	delete(s.entries, id)
	for i, orderID := range s.order {
		if orderID == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	out := ExportArtifact{
		ExportArtifactMeta: entry.meta,
		Config:             append([]byte(nil), entry.config...),
		QRPNG:              append([]byte(nil), entry.qr...),
	}
	zeroBytes(entry.config)
	zeroBytes(entry.qr)
	return out, true
}

// Discard removes an artifact created during a failed confirmation without
// returning its contents.
func (s *ExportArtifactStore) Discard(actorID, id string) {
	if s == nil || actorID == "" || !validArtifactID(id) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.meta.ActorID != actorID {
		return
	}
	zeroBytes(entry.config)
	zeroBytes(entry.qr)
	delete(s.entries, id)
	for i, orderID := range s.order {
		if orderID == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}
