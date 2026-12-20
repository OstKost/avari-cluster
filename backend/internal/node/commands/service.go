// Package commands coordinates authorization and durable owner decisions.
package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type Authorizer interface {
	// Verify must bind the entire command to its independently issued grant,
	// signature, cluster and current trust state. The envelope contains no secrets.
	Verify(context.Context, profiles.Command, []byte) error
}

var ErrAuthorization = errors.New("command authorization failed")

type Store interface {
	RejectRevoked(context.Context, string, profiles.Command, []byte) error
	AcceptVerified(context.Context, profiles.Command, []byte, [32]byte) (bool, error)
	RecordDenial(context.Context, profiles.Command, string, string) error
	SignedCommand(context.Context, string) (profiles.Command, []byte, error)
	Decide(context.Context, string, string) (profiles.Decision, error)
}

type Service struct {
	nodeID     string
	store      Store
	authorizer Authorizer
}

func New(nodeID string, store Store, authorizer Authorizer) (*Service, error) {
	if nodeID == "" || store == nil || authorizer == nil {
		return nil, errors.New("node ID, store and authorizer are required")
	}
	return &Service{nodeID: nodeID, store: store, authorizer: authorizer}, nil
}

func (s *Service) Submit(ctx context.Context, cmd profiles.Command, envelope []byte) (bool, error) {
	if err := cmd.Validate(); err != nil {
		return false, err
	}
	if len(envelope) == 0 || len(envelope) > 65536 {
		return false, profiles.ErrInvalid
	}
	var actor [32]byte
	var err error
	if auth, ok := s.authorizer.(interface {
		VerifyActor(context.Context, profiles.Command, []byte) ([32]byte, error)
	}); ok {
		actor, err = auth.VerifyActor(ctx, cmd, envelope)
	} else {
		err = s.authorizer.Verify(ctx, cmd, envelope)
	}
	if err != nil {
		return false, s.denied(ctx, cmd, "admission", "Denied", fmt.Errorf("%w: %w", ErrAuthorization, err))
	}
	created, err := s.store.AcceptVerified(ctx, cmd, envelope, actor)
	if errors.Is(err, profiles.ErrOperationIDReuse) || errors.Is(err, profiles.ErrEnvelopeMismatch) {
		return false, s.denied(ctx, cmd, "admission", "Reuse", err)
	}
	return created, err
}

func (s *Service) denied(ctx context.Context, cmd profiles.Command, stage, outcome string, cause error) error {
	if err := s.store.RecordDenial(ctx, cmd, stage, outcome); err != nil {
		return errors.Join(cause, fmt.Errorf("audit denial: %w", err))
	}
	return cause
}

// DeliverPending handles a command already queued by a peer. Unlike a
// direct client denial, an authenticated revocation needs a durable reply.
func (s *Service) DeliverPending(ctx context.Context, cmd profiles.Command, envelope []byte) error {
	if cmd.OwnerID != s.nodeID {
		return profiles.ErrNotOwner
	}
	if _, err := s.Submit(ctx, cmd, envelope); err != nil {
		if errors.Is(err, profiles.ErrGrantRevoked) {
			return s.store.RejectRevoked(ctx, s.nodeID, cmd, envelope)
		}
		return err
	}
	_, err := s.Decide(ctx, cmd.OperationID)
	return err
}

// Decide revalidates the original envelope against current trust before the
// owner records a result. A revoked grant cannot be applied from a pending job.
func (s *Service) Decide(ctx context.Context, operationID string) (profiles.Decision, error) {
	cmd, envelope, err := s.store.SignedCommand(ctx, operationID)
	if err != nil {
		return profiles.Decision{}, err
	}
	if cmd.OwnerID != s.nodeID {
		return profiles.Decision{}, s.denied(ctx, cmd, "decision", "NotOwner", profiles.ErrNotOwner)
	}
	if err := s.authorizer.Verify(ctx, cmd, envelope); err != nil {
		if errors.Is(err, profiles.ErrGrantRevoked) {
			if persist := s.store.RejectRevoked(ctx, s.nodeID, cmd, envelope); persist != nil {
				return profiles.Decision{}, errors.Join(err, persist)
			}
			return profiles.Decision{Status: profiles.DecisionRejected}, err
		}
		return profiles.Decision{}, s.denied(ctx, cmd, "decision", "Denied", fmt.Errorf("authorize owner decision: %w", err))
	}
	return s.store.Decide(ctx, s.nodeID, operationID)
}

// AuthorizeExecution checks the stored signed command against current trust
// immediately before the runtime processes a previously accepted operation.
func (s *Service) AuthorizeExecution(ctx context.Context, operationID string) error {
	cmd, envelope, err := s.store.SignedCommand(ctx, operationID)
	if err != nil {
		return err
	}
	if cmd.OwnerID != s.nodeID {
		return s.denied(ctx, cmd, "runtime", "NotOwner", profiles.ErrNotOwner)
	}
	if err := s.authorizer.Verify(ctx, cmd, envelope); err != nil {
		return s.denied(ctx, cmd, "runtime", "Denied", fmt.Errorf("authorize execution: %w", err))
	}
	return nil
}
