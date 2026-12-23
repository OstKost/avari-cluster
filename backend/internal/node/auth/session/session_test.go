package session

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$") || strings.Contains(encoded, "correct horse") {
		t.Fatalf("unexpected hash format: %s", encoded)
	}
	ok, err := VerifyPassword(encoded, "correct horse battery staple")
	if err != nil || !ok {
		t.Fatalf("valid password rejected: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword(encoded, "wrong password")
	if err != nil || ok {
		t.Fatalf("wrong password accepted: ok=%v err=%v", ok, err)
	}
	rehash, err := NeedsRehash(encoded)
	if err != nil || rehash {
		t.Fatalf("unexpected rehash decision: %v %v", rehash, err)
	}
	weak, err := HashPasswordWith("secret", PasswordParams{Memory: 8 * 1024, Iterations: 1, Threads: 1, SaltLength: 16, KeyLength: 32})
	if err != nil {
		t.Fatal(err)
	}
	rehash, err = NeedsRehash(weak)
	if err != nil || !rehash {
		t.Fatalf("weak hash should need rehash: %v %v", rehash, err)
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=65536,t=3,p=1$bad$bad", "$argon2i$v=19$m=65536,t=3,p=1$c2FsdHNhbHRzYWx0c2FsdA$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5"} {
		if _, err := VerifyPassword(bad, "x"); err == nil {
			t.Fatalf("malformed hash accepted: %q", bad)
		}
	}
	if _, err := HashPassword(""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty password: %v", err)
	}
}

func TestValidatePasswordPolicy(t *testing.T) {
	for _, valid := range []string{"abc123", "pass1word", "Пароль1", "a1bcde"} {
		if err := ValidatePasswordPolicy(valid, "login"); err != nil {
			t.Fatalf("valid password %q rejected: %v", valid, err)
		}
		if err := ValidatePasswordPolicy(valid, valid); err != nil {
			t.Fatalf("login equality must not be required %q: %v", valid, err)
		}
	}
	for _, weak := range []string{"", "short", "abc12", "abcdef", "123456", "     1", strings.Repeat("a1", 129)} {
		if err := ValidatePasswordPolicy(weak, "login"); !errors.Is(err, ErrWeakPassword) {
			t.Fatalf("weak password %q accepted: %v", weak, err)
		}
	}
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	store := NewMemoryStore()
	manager, err := NewManager(Config{ClusterID: "cluster-a", NodeID: "node-a", IdleTTL: 30 * time.Minute, AbsoluteTTL: 8 * time.Hour, Store: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	raw, csrf, issued, err := manager.Issue(ctx, "actor-1", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" || csrf == "" || issued.ActorID != "actor-1" || issued.Role != "admin" || issued.NodeID != "node-a" {
		t.Fatalf("unexpected issued session: %+v", issued)
	}
	if !VerifyCSRF(issued, csrf) || VerifyCSRF(issued, "wrong") {
		t.Fatal("csrf verification failed")
	}
	loaded, err := manager.Authenticate(ctx, raw)
	if err != nil || loaded.ActorID != "actor-1" {
		t.Fatalf("authenticate failed: %+v %v", loaded, err)
	}
	if _, err := manager.Authenticate(ctx, raw+"x"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("foreign token: %v", err)
	}
	// Another Node with a separate store cannot accept this token.
	other, err := NewManager(Config{ClusterID: "cluster-a", NodeID: "node-b", IdleTTL: time.Hour, AbsoluteTTL: 2 * time.Hour, Store: NewMemoryStore(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("cross-node token accepted: %v", err)
	}
	// Rotate invalidates the old token and preserves absolute lifetime.
	rotated, newCSRF, rotatedSession, err := manager.Rotate(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if rotated == raw || newCSRF == csrf || rotatedSession.CreatedAt != issued.CreatedAt {
		t.Fatal("rotation did not replace credentials")
	}
	if _, err := manager.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("old token survived rotation: %v", err)
	}
	if _, err := manager.Authenticate(ctx, rotated); err != nil {
		t.Fatalf("rotated token rejected: %v", err)
	}
	// Idle expiry removes the session.
	now = now.Add(31 * time.Minute)
	if _, err := manager.Authenticate(ctx, rotated); !errors.Is(err, ErrExpired) {
		t.Fatalf("idle expiry: %v", err)
	}
}

func TestSessionAbsoluteExpiryAndRevokeActor(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	store := NewMemoryStore()
	manager, err := NewManager(Config{ClusterID: "cluster-a", NodeID: "node-a", IdleTTL: time.Hour, AbsoluteTTL: 2 * time.Hour, Store: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	first, _, _, err := manager.Issue(ctx, "actor-1", "user")
	if err != nil {
		t.Fatal(err)
	}
	second, _, _, err := manager.Issue(ctx, "actor-1", "user")
	if err != nil {
		t.Fatal(err)
	}
	other, _, _, err := manager.Issue(ctx, "actor-2", "user")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.RevokeActor(ctx, "actor-1"); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{first, second} {
		if _, err := manager.Authenticate(ctx, token); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("actor session survived revoke: %v", err)
		}
	}
	if _, err := manager.Authenticate(ctx, other); err != nil {
		t.Fatalf("unrelated actor revoked: %v", err)
	}
	// Keep LastSeen fresh to isolate absolute expiry.
	for range 2 {
		now = now.Add(50 * time.Minute)
		if _, err := manager.Authenticate(ctx, other); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(30 * time.Minute)
	if _, err := manager.Authenticate(ctx, other); !errors.Is(err, ErrExpired) {
		t.Fatalf("absolute expiry: %v", err)
	}
}

func TestSQLiteStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 123)
	manager, err := NewManager(Config{ClusterID: "cluster-a", NodeID: "node-a", IdleTTL: time.Hour, AbsoluteTTL: 2 * time.Hour, Store: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	raw, csrf, _, err := manager.Issue(ctx, "actor-1", "admin")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := manager.Authenticate(ctx, raw)
	if err != nil || loaded.ActorID != "actor-1" || !VerifyCSRF(loaded, csrf) {
		t.Fatalf("sqlite session load failed: %+v %v", loaded, err)
	}
	rotated, _, _, err := manager.Rotate(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Authenticate(ctx, raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("old token survived rotation: %v", err)
	}
	if _, err := manager.Authenticate(ctx, rotated); err != nil {
		t.Fatalf("rotated token rejected: %v", err)
	}
	if err := manager.RevokeActor(ctx, "actor-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Authenticate(ctx, rotated); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("revoked token accepted: %v", err)
	}
}

func TestCookieAttributes(t *testing.T) {
	c := NewCookie("token", 30*time.Minute)
	if c.Name != CookieName || !c.Secure || !c.HttpOnly || c.SameSite != 2 || c.Path != "/" || c.MaxAge != 1800 || !strings.HasPrefix(c.Name, "__Host-") {
		t.Fatalf("unexpected cookie: %+v", c)
	}
	clear := ClearCookie()
	if clear.MaxAge != -1 || !clear.Secure || !clear.HttpOnly {
		t.Fatalf("unexpected clear cookie: %+v", clear)
	}
	if _, err := NewManager(Config{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid config accepted: %v", err)
	}
}
