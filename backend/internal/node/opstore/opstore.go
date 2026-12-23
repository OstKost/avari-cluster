// Package opstore holds the shared, storage-agnostic semantics of durable
// idempotent operations: the operation status vocabulary, request digests and
// replay/conflict decisions. Domain packages keep their own tables and
// business transitions but must use these helpers instead of parallel copies.
package opstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Status is the durable lifecycle of an admitted operation.
type Status string

const (
	AcceptedLocally Status = "AcceptedLocally"
	Applying        Status = "Applying"
	Applied         Status = "Applied"
	Conflict        Status = "Conflict"
)

// ErrConflict means an operation ID was reused for a different request.
var ErrConflict = errors.New("operation ID conflict")

// Valid reports whether s is one of the canonical operation statuses.
func (s Status) Valid() bool {
	switch s {
	case AcceptedLocally, Applying, Applied, Conflict:
		return true
	}
	return false
}

// Entry identifies the request bound to an operation ID. A retry with the same
// operation ID is accepted only when kind, actor and digest all match.
type Entry struct {
	OperationID string
	Kind        string
	ActorID     string
	Digest      string
}

// SameRequest reports whether a stored entry describes the same request.
func (e Entry) SameRequest(kind, actorID, digest string) bool {
	return e.Kind == kind && e.ActorID == actorID && e.Digest == digest
}

// Replay checks an existing entry against a retried request. Found=false means
// the operation ID has not been used yet.
func Replay(existing Entry, kind, actorID, digest string) (found bool, err error) {
	if existing.OperationID == "" {
		return false, nil
	}
	if !existing.SameRequest(kind, actorID, digest) {
		return true, ErrConflict
	}
	return true, nil
}

// Digest computes the canonical request digest used for idempotent operations:
// SHA-256 over the JSON array of [kind, fields...].
func Digest(kind string, fields ...string) string {
	parts := append([]string{kind}, fields...)
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
