// Package profiles defines owner decisions for profile desired state.
package profiles

import (
	"errors"
	"fmt"
)

var (
	ErrInvalid          = errors.New("invalid profile command")
	ErrNotOwner         = errors.New("node is not the profile owner")
	ErrConflict         = errors.New("profile version conflict")
	ErrOperationIDReuse = errors.New("operation ID already used for a different command")
	ErrEnvelopeMismatch = errors.New("operation ID is associated with a different signed envelope")
	ErrNotFound         = errors.New("operation not found")
)

type Kind string

const (
	Create  Kind = "create"
	Block   Kind = "block"
	Unblock Kind = "unblock"
	Revoke  Kind = "revoke"
	Rotate  Kind = "rotate"
)

// Profile is desired state. Revoked does not indicate that the runtime has
// applied a revocation. Runtime observations must be tracked separately.
type Profile struct {
	ID        string
	OwnerID   string
	Protocol  string
	Version   uint64
	Revoked   bool
	Blocked   bool   `json:",omitempty"`
	RotatedAt uint64 `json:",omitempty"`
}

// RotatedAt is a profile version. Zero denotes the initial credential.
func (p Profile) ValidRotation() bool {
	return p.RotatedAt == 0 || p.RotatedAt >= 2 && (p.RotatedAt < p.Version || p.RotatedAt == p.Version && !p.Blocked && !p.Revoked)
}

// RotationFollows checks that compacting intermediate versions cannot roll
// back a credential or introduce a rotation in an already observed version.
func (p Profile) RotationFollows(old Profile) bool {
	return p.RotatedAt == old.RotatedAt || p.RotatedAt > old.Version
}

type Command struct {
	OperationID     string
	ProfileID       string
	OwnerID         string
	Protocol        string
	ExpectedVersion uint64
	Kind            Kind
}

type DecisionStatus string

const (
	DecisionAccepted DecisionStatus = "Accepted"
	DecisionConflict DecisionStatus = "Conflict"
)

// Decision is the Owner's result for a command, before runtime confirmation.
type Decision struct {
	RejectionDigest string `json:",omitempty"`
	Status          DecisionStatus
	Profile         *Profile
}

// OwnerResult distinguishes an Owner decision from runtime confirmation.
type OwnerResult struct {
	Decision Decision
	Applied  bool
	Failed   bool
}

// Validate checks the command's shape independently of current profile state.
// Authorization and version checks are performed by the caller and owner.
func (cmd Command) Validate() error {
	if cmd.OperationID == "" || cmd.ProfileID == "" || cmd.OwnerID == "" {
		return ErrInvalid
	}
	switch cmd.Kind {
	case Create:
		if cmd.Protocol == "" || cmd.ExpectedVersion != 0 {
			return ErrInvalid
		}
	case Block, Unblock, Revoke, Rotate:
		if cmd.ExpectedVersion == 0 || (cmd.Kind == Rotate && cmd.Protocol != "") {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Decide computes a desired-state transition. The caller must authorize the
// command, serialize decisions on the owner and persist the result atomically
// with operation deduplication. No runtime operation is performed here.
func Decide(nodeID string, current *Profile, cmd Command) (Profile, error) {
	if nodeID == "" {
		return Profile{}, ErrInvalid
	}
	if err := cmd.Validate(); err != nil {
		return Profile{}, err
	}
	if nodeID != cmd.OwnerID {
		return Profile{}, ErrNotOwner
	}
	if current != nil && (current.ID != cmd.ProfileID || current.OwnerID != cmd.OwnerID) {
		return Profile{}, ErrConflict
	}

	switch cmd.Kind {
	case Create:
		if current != nil {
			return Profile{}, ErrConflict
		}
		return Profile{ID: cmd.ProfileID, OwnerID: cmd.OwnerID, Protocol: cmd.Protocol, Version: 1}, nil
	case Block, Unblock, Revoke, Rotate:
		if current == nil || current.Version != cmd.ExpectedVersion || current.Revoked {
			return Profile{}, ErrConflict
		}
		if current.Version == ^uint64(0) {
			return Profile{}, fmt.Errorf("%w: profile version exhausted", ErrConflict)
		}
		next := *current
		next.Version++
		if cmd.Kind == Rotate {
			if current.Blocked {
				return Profile{}, ErrConflict
			}
			next.RotatedAt = next.Version
			return next, nil
		}
		if cmd.Kind != Revoke && current.Blocked == (cmd.Kind == Block) {
			return Profile{}, ErrConflict
		}
		next.Revoked = cmd.Kind == Revoke
		next.Blocked = cmd.Kind == Block
		return next, nil
	default:
		return Profile{}, ErrInvalid
	}
}

// ValidateTransition checks a serialized runtime mutation against the same
// lifecycle rules as the Owner. The runtime receives no grants or credentials.
func ValidateTransition(id string, previous *Profile, next Profile) error {
	cmd := Command{OwnerID: next.OwnerID, OperationID: id, ProfileID: next.ID}
	if previous == nil {
		cmd.Kind = Create
		cmd.Protocol = next.Protocol
	} else {
		cmd.ExpectedVersion = previous.Version
		switch {
		case next.Revoked:
			cmd.Kind = Revoke
		case next.Blocked:
			cmd.Kind = Block
		case next.RotatedAt == next.Version:
			cmd.Kind = Rotate
		default:
			cmd.Kind = Unblock
		}
	}
	expected, err := Decide(next.OwnerID, previous, cmd)
	if err != nil || expected != next {
		return ErrConflict
	}
	return nil
}
