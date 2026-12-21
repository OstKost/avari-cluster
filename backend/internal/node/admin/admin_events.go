package admin

import (
	"context"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// ApplyAuthorityEvent verifies and applies a signed authority event delivered
// by the trusted operator mTLS contour. The event type is bound by the JWS
// header; the body is verified with the pinned authority public key.
func (s *Store) ApplyAuthorityEvent(ctx context.Context, token string) error {
	switch headerTypeWithoutVerify(token) {
	case MembershipEventType:
		return s.ApplyMembershipAuthorityEvent(ctx, token)
	case NodeEventType:
		return s.ApplyNodeAuthorityEvent(ctx, token)
	case GrantEventType:
		return s.OnGrantAuthorityEvent(ctx, token)
	case CheckpointType:
		info, err := s.VerifyCheckpointToken(token)
		if err != nil {
			return err
		}
		if s.freshness == nil {
			return ErrUnavailable
		}
		if err := s.freshness.Accept(ctx, token); err != nil {
			if errors.Is(err, trust.ErrStale) {
				return ErrConflict
			}
			return ErrForbidden
		}
		_ = info
		return s.OnCheckpointAccepted(ctx, token)
	default:
		return ErrInvalid
	}
}

// ResolveAppliedAuthorityEvent is called by the existing operator mTLS event
// routes after trust.SignedRegistry or trust.Freshness accepted a token. It
// resolves matching pending operations without applying the mutation twice.
func (s *Store) ResolveAppliedAuthorityEvent(ctx context.Context, token string) error {
	switch headerTypeWithoutVerify(token) {
	case GrantEventType:
		// Existing operator routes also deliver legacy/catalog grant events.
		// Only v3 admin grants have pending admin handoffs; resolution here is
		// best-effort and must not fail an already accepted authority event.
		_ = s.OnGrantAuthorityEvent(ctx, token)
	case CheckpointType:
		_ = s.OnCheckpointAccepted(ctx, token)
	}
	return nil
}
