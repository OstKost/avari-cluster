package trust

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const CheckpointType = "avari-trust-checkpoint-v1"

var ErrStale = errors.New("fresh complete trust history required")

// Fingerprint the set rather than local sequence numbers. Each authority-signed
// token has its own entity and version. SQL uniqueness prevents duplicates.
func history(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (int64, []byte, error) {
	rows, err := db.QueryContext(ctx, "SELECT event_jws FROM trust_events ORDER BY event_jws COLLATE BINARY")
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	h := sha256.New()
	var count int64
	for rows.Next() {
		var token []byte
		if err := rows.Scan(&token); err != nil {
			return 0, nil, err
		}
		digest := sha256.Sum256(token)
		h.Write(digest[:])
		count++
	}
	return count, h.Sum(nil), rows.Err()
}

// CheckpointPayload is intended for the offline issuer's complete journal.
func (r *SignedRegistry) CheckpointPayload(ctx context.Context, node, challenge string, now time.Time, ttl time.Duration) ([]any, error) {
	nonce, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(nonce) != 32 || base64.RawURLEncoding.EncodeToString(nonce) != challenge || ttl < time.Second || ttl%time.Second != 0 || now.Unix() <= 0 {
		return nil, ErrUnauthorized
	}
	if _, err := r.ResolveOwner(ctx, node); err != nil {
		return nil, err
	}
	n, digest, err := history(ctx, r.db)
	if err != nil {
		return nil, err
	}
	return []any{CheckpointType, r.cluster, node, challenge, now.Unix(), now.Add(ttl).Unix(), n, digest}, nil
}

// Freshness deliberately keeps no usable proof across a process restart.
type Freshness struct {
	registry               *SignedRegistry
	node                   string
	maxAge                 time.Duration
	now                    func() time.Time
	mu                     sync.Mutex
	challenge              string
	issued, expires, count int64
	deadline               time.Time
	digest                 []byte
}

func NewFreshness(reg *SignedRegistry, node string, maxAge time.Duration, now func() time.Time) (*Freshness, error) {
	if reg == nil || node == "" || now == nil || maxAge < 0 || maxAge%time.Second != 0 {
		return nil, ErrUnauthorized
	}
	f := &Freshness{registry: reg, node: node, maxAge: maxAge, now: now}
	f.reset()
	return f, nil
}
func (f *Freshness) reset() {
	var b [32]byte
	rand.Read(b[:])
	f.challenge = base64.RawURLEncoding.EncodeToString(b[:])
	f.digest = nil
}
func (f *Freshness) Challenge() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.challenge
}
func (f *Freshness) GrantActive(ctx context.Context, cluster, id, grant string) (bool, error) {
	return f.registry.GrantActive(ctx, cluster, id, grant)
}
func (f *Freshness) Accept(ctx context.Context, token string) error {
	if len(token) == 0 || len(token) > 65536 {
		return ErrUnauthorized
	}
	payload, err := verifyJWS(token, CheckpointType, f.registry.root)
	if err != nil {
		return ErrUnauthorized
	}
	a, ok := array(payload, 8)
	var typ, cluster, node, challenge string
	var issued, expires, count int64
	var digest []byte
	if !ok || !decode(a[0], &typ) || !decode(a[1], &cluster) || !decode(a[2], &node) || !decode(a[3], &challenge) || !decode(a[4], &issued) || !decode(a[5], &expires) || !decode(a[6], &count) || !decode(a[7], &digest) || typ != CheckpointType || cluster != f.registry.cluster || node != f.node || issued <= 0 || expires <= issued || count < 1 || len(digest) != sha256.Size {
		return ErrUnauthorized
	}
	f.mu.Lock()
	if challenge != f.challenge {
		f.mu.Unlock()
		return ErrUnauthorized
	}
	// Consume even a mismatched checkpoint. An older success must not conceal
	// the fact that the issuer has already observed additional events.
	f.reset()
	generation := f.challenge
	f.mu.Unlock()
	now := f.now()
	if expires-issued > int64(f.maxAge/time.Second) || now.Unix() < issued || now.Unix() >= expires {
		return ErrStale
	}
	local, sum, err := history(ctx, f.registry.db)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if generation != f.challenge || local != count || !bytes.Equal(sum, digest) || f.now().Unix() >= expires {
		return ErrStale
	}
	f.issued, f.expires, f.count, f.digest = issued, expires, count, digest
	f.deadline = now.Add(time.Unix(expires, 0).Sub(now))
	return nil
}

func (f *Freshness) RequireFresh(ctx context.Context) error { return f.check(ctx, "", "") }

// CheckCritical reads the exact grant and history from one SQLite snapshot.
func (f *Freshness) CheckCritical(ctx context.Context, cluster, id, grant string) error {
	if cluster != f.registry.cluster || id == "" || grant == "" {
		return ErrUnauthorized
	}
	return f.check(ctx, id, grant)
}

func (f *Freshness) check(ctx context.Context, id, grant string) error {
	f.mu.Lock()
	if f.digest == nil {
		f.mu.Unlock()
		return ErrStale
	}
	generation := f.challenge
	f.mu.Unlock()
	tx, err := f.registry.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if id != "" {
		var active bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM grants WHERE grant_id=? AND grant_jws=? AND revoked=0)", id, grant).Scan(&active); err != nil {
			return err
		}
		if !active {
			return ErrUnauthorized
		}
	}
	count, digest, err := history(ctx, tx)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if generation != f.challenge {
		return ErrStale
	}
	now := f.now()
	if now.Unix() < f.issued || now.Unix() >= f.expires || !now.Before(f.deadline) || count != f.count || !bytes.Equal(digest, f.digest) {
		f.digest = nil
		return ErrStale
	}
	return ctx.Err()
}
