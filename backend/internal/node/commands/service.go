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
	AcceptSigned(context.Context, profiles.Command, []byte) (bool, error)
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
	if err := s.authorizer.Verify(ctx, cmd, envelope); err != nil {
		return false, fmt.Errorf("%w: %w", ErrAuthorization, err)
	}
	return s.store.AcceptSigned(ctx, cmd, envelope)
}

// Decide revalidates the original envelope against current trust before the
// owner records a result. A revoked grant cannot be applied from a pending job.
func (s *Service) Decide(ctx context.Context, operationID string) (profiles.Decision, error) {
	cmd, envelope, err := s.store.SignedCommand(ctx, operationID)
	if err != nil {
		return profiles.Decision{}, err
	}
	if cmd.OwnerID != s.nodeID {
		return profiles.Decision{}, profiles.ErrNotOwner
	}
	if err := s.authorizer.Verify(ctx, cmd, envelope); err != nil {
		return profiles.Decision{}, fmt.Errorf("authorize owner decision: %w", err)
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
		return profiles.ErrNotOwner
	}
	if err := s.authorizer.Verify(ctx, cmd, envelope); err != nil {
		return fmt.Errorf("authorize execution: %w", err)
	}
	return nil
}
