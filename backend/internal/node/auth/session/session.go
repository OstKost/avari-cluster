// Package session contains password and opaque-session primitives for Web
// Admin, Web ЛК and TMA according to the Security ADR. Sessions are local to
// one Node and are never accepted as global bearer tokens.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const CookieName = "__Host-avari_session"

var (
	ErrInvalid      = errors.New("invalid auth input")
	ErrInvalidToken = errors.New("invalid session token")
	ErrExpired      = errors.New("session expired")
	ErrNotFound     = errors.New("session not found")
	ErrInvalidHash  = errors.New("invalid password hash")
	ErrCSRFMismatch = errors.New("csrf token mismatch")
)

// PasswordParams are versioned Argon2id parameters stored in the encoded hash.
type PasswordParams struct {
	Memory     uint32
	Iterations uint32
	Threads    uint8
	SaltLength uint32
	KeyLength  uint32
}

// DefaultPasswordParams are pilot parameters for the first release. They are
// stored in every hash so parameters can be raised without breaking old users.
var DefaultPasswordParams = PasswordParams{Memory: 64 * 1024, Iterations: 3, Threads: 1, SaltLength: 16, KeyLength: 32}

// ErrWeakPassword is returned when a registration password does not meet the
// account password policy.
var ErrWeakPassword = errors.New("password does not meet policy")

// MinPasswordLength is the minimum password length for registration and
// password reset requests.
const MinPasswordLength = 6

// MaxPasswordLength is the maximum password length for new passwords.
const MaxPasswordLength = 256

// ValidatePasswordPolicy enforces the account password policy: 6..256
// characters, at least one letter and at least one digit. The login argument
// is kept for source compatibility with older callers and is not used.
func ValidatePasswordPolicy(password, _ string) error {
	length := utf8.RuneCountInString(password)
	if length < MinPasswordLength || length > MaxPasswordLength {
		return ErrWeakPassword
	}
	hasLetter, hasDigit := false, false
	for _, r := range password {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return ErrWeakPassword
	}
	return nil
}

// HashPassword hashes a password with Argon2id and a per-password random salt.
func HashPassword(password string) (string, error) {
	return HashPasswordWith(password, DefaultPasswordParams)
}

func HashPasswordWith(password string, params PasswordParams) (string, error) {
	if password == "" || len(password) > 1024 || params.Memory < 8*1024 || params.Iterations == 0 || params.Threads == 0 || params.SaltLength < 16 || params.SaltLength > 64 || params.KeyLength < 16 || params.KeyLength > 64 {
		return "", ErrInvalid
	}
	salt := make([]byte, params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Threads, params.KeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, params.Memory, params.Iterations, params.Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword checks a password against an encoded Argon2id hash.
func VerifyPassword(encoded, password string) (bool, error) {
	params, salt, key, err := parsePasswordHash(encoded)
	if err != nil {
		return false, err
	}
	if password == "" || len(password) > 1024 {
		return false, nil
	}
	other := argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Threads, params.KeyLength)
	return subtle.ConstantTimeCompare(key, other) == 1, nil
}

// NeedsRehash reports whether a valid encoded hash uses weaker parameters
// than DefaultPasswordParams.
func NeedsRehash(encoded string) (bool, error) {
	params, _, _, err := parsePasswordHash(encoded)
	if err != nil {
		return false, err
	}
	d := DefaultPasswordParams
	return params.Memory < d.Memory || params.Iterations < d.Iterations || params.Threads < d.Threads || params.KeyLength < d.KeyLength, nil
}

func parsePasswordHash(encoded string) (PasswordParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || !strings.HasPrefix(parts[2], "v=") {
		return PasswordParams{}, nil, nil, ErrInvalidHash
	}
	version, err := strconv.Atoi(strings.TrimPrefix(parts[2], "v="))
	if err != nil || version != argon2.Version {
		return PasswordParams{}, nil, nil, ErrInvalidHash
	}
	var params PasswordParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.Memory, &params.Iterations, &params.Threads); err != nil || params.Memory < 8*1024 || params.Memory > 1024*1024 || params.Iterations == 0 || params.Iterations > 16 || params.Threads == 0 || params.Threads > 32 {
		return PasswordParams{}, nil, nil, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return PasswordParams{}, nil, nil, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return PasswordParams{}, nil, nil, ErrInvalidHash
	}
	params.SaltLength = uint32(len(salt))
	params.KeyLength = uint32(len(key))
	return params, salt, key, nil
}

// Session is the server-side state bound to a hashed opaque token.
type Session struct {
	TokenHash [32]byte
	ActorID   string
	Role      string
	ClusterID string
	NodeID    string
	CSRFHash  [32]byte
	CreatedAt time.Time
	LastSeen  time.Time
}

// Store persists sessions by token hash. Implementations may use SQLite; the
// in-memory store is provided for tests and isolated fixtures.
type Store interface {
	Put(context.Context, Session) error
	Get(context.Context, [32]byte) (Session, error)
	Update(context.Context, Session) error
	Delete(context.Context, [32]byte) error
	DeleteActor(context.Context, string) error
}

// Config configures one Node's session issuer.
type Config struct {
	ClusterID   string
	NodeID      string
	IdleTTL     time.Duration
	AbsoluteTTL time.Duration
	Store       Store
	Now         func() time.Time
}

type Manager struct {
	clusterID   string
	nodeID      string
	idleTTL     time.Duration
	absoluteTTL time.Duration
	store       Store
	now         func() time.Time
}

func NewManager(cfg Config) (*Manager, error) {
	if cfg.ClusterID == "" || cfg.NodeID == "" || cfg.IdleTTL <= 0 || cfg.AbsoluteTTL <= 0 || cfg.IdleTTL > cfg.AbsoluteTTL || cfg.Store == nil {
		return nil, ErrInvalid
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Manager{clusterID: cfg.ClusterID, nodeID: cfg.NodeID, idleTTL: cfg.IdleTTL, absoluteTTL: cfg.AbsoluteTTL, store: cfg.Store, now: now}, nil
}

// TokenHash returns the SHA-256 key used for storage and lookup.
func TokenHash(raw string) [32]byte { return sha256.Sum256([]byte(raw)) }

func randomToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// Issue creates a new Node-local session and returns the raw token and CSRF
// token. Only hashes are stored. The caller sets CookieName with NewCookie.
func (m *Manager) Issue(ctx context.Context, actorID, role string) (string, string, Session, error) {
	if actorID == "" || role == "" {
		return "", "", Session{}, ErrInvalid
	}
	now := m.now()
	return m.issueAt(ctx, actorID, role, now, now)
}

func (m *Manager) issueAt(ctx context.Context, actorID, role string, createdAt, now time.Time) (string, string, Session, error) {
	token, err := randomToken()
	if err != nil {
		return "", "", Session{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return "", "", Session{}, err
	}
	s := Session{
		TokenHash: TokenHash(token),
		ActorID:   actorID,
		Role:      role,
		ClusterID: m.clusterID,
		NodeID:    m.nodeID,
		CSRFHash:  TokenHash(csrf),
		CreatedAt: createdAt,
		LastSeen:  now,
	}
	if err := m.store.Put(ctx, s); err != nil {
		return "", "", Session{}, err
	}
	return token, csrf, s, nil
}

// Authenticate loads and validates a raw token for this Node, updates
// LastSeen and rejects sessions from another cluster/Node or beyond TTL.
func (m *Manager) Authenticate(ctx context.Context, raw string) (Session, error) {
	if raw == "" {
		return Session{}, ErrInvalidToken
	}
	s, err := m.store.Get(ctx, TokenHash(raw))
	if errors.Is(err, ErrNotFound) {
		return Session{}, ErrInvalidToken
	}
	if err != nil {
		return Session{}, err
	}
	now := m.now()
	if s.ClusterID != m.clusterID || s.NodeID != m.nodeID {
		return Session{}, ErrInvalidToken
	}
	if !now.Before(s.CreatedAt.Add(m.absoluteTTL)) || !now.Before(s.LastSeen.Add(m.idleTTL)) {
		_ = m.store.Delete(ctx, s.TokenHash)
		return Session{}, ErrExpired
	}
	s.LastSeen = now
	if err := m.store.Update(ctx, s); err != nil {
		return Session{}, err
	}
	return s, nil
}

// VerifyCSRF compares a presented CSRF token to the hash bound to the session.
func VerifyCSRF(s Session, presented string) bool {
	if presented == "" {
		return false
	}
	hash := TokenHash(presented)
	return subtle.ConstantTimeCompare(s.CSRFHash[:], hash[:]) == 1
}

// Rotate replaces the session token while preserving actor, role and absolute
// lifetime. The old token stops working immediately.
func (m *Manager) Rotate(ctx context.Context, raw string) (string, string, Session, error) {
	old, err := m.Authenticate(ctx, raw)
	if err != nil {
		return "", "", Session{}, err
	}
	if err := m.store.Delete(ctx, old.TokenHash); err != nil {
		return "", "", Session{}, err
	}
	return m.issueAt(ctx, old.ActorID, old.Role, old.CreatedAt, m.now())
}

// Revoke deletes one session by its raw token. Unknown tokens are ignored.
func (m *Manager) Revoke(ctx context.Context, raw string) error {
	if raw == "" {
		return ErrInvalidToken
	}
	err := m.store.Delete(ctx, TokenHash(raw))
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// RevokeActor removes all sessions of an actor on this Node.
func (m *Manager) RevokeActor(ctx context.Context, actorID string) error {
	if actorID == "" {
		return ErrInvalid
	}
	return m.store.DeleteActor(ctx, actorID)
}

// NewCookie builds the __Host- session cookie required by the Security ADR.
func NewCookie(raw string, maxAge time.Duration) *http.Cookie {
	seconds := int(maxAge / time.Second)
	if seconds < 0 {
		seconds = 0
	}
	return &http.Cookie{Name: CookieName, Value: raw, Path: "/", MaxAge: seconds, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// ClearCookie expires the session cookie.
func ClearCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// MemoryStore is a concurrency-safe Store for tests and isolated fixtures.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[[32]byte]Session
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{sessions: make(map[[32]byte]Session)} }

func (s *MemoryStore) Put(_ context.Context, session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[session.TokenHash]; exists {
		return ErrInvalid
	}
	s.sessions[session.TokenHash] = session
	return nil
}

func (s *MemoryStore) Get(_ context.Context, hash [32]byte) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return session, nil
}

func (s *MemoryStore) Update(_ context.Context, session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[session.TokenHash]; !ok {
		return ErrNotFound
	}
	s.sessions[session.TokenHash] = session
	return nil
}

func (s *MemoryStore) Delete(_ context.Context, hash [32]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[hash]; !ok {
		return ErrNotFound
	}
	delete(s.sessions, hash)
	return nil
}

func (s *MemoryStore) DeleteActor(_ context.Context, actorID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, session := range s.sessions {
		if session.ActorID == actorID {
			delete(s.sessions, hash)
		}
	}
	return nil
}
