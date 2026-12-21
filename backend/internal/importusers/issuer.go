package importusers

import (
	"context"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

// NodeProfileIssuer issues a new profile through the real Node command,
// owner decision and runtime reconciliation path using a synthetic/signed
// authorizer configured by the caller. The legacy credential is never reused.
type NodeProfileIssuer struct {
	NodeID  string
	Store   *storage.Store
	Service *commands.Service
	Gate    runtime.Gate
}

func (n *NodeProfileIssuer) IssueProfile(ctx context.Context, actorID, profileID, operationID, protocol string) (ProfileResult, error) {
	if n.NodeID == "" || n.Store == nil || n.Service == nil || n.Gate == nil || actorID == "" || profileID == "" || operationID == "" || protocol == "" {
		return ProfileResult{}, ErrInvalid
	}
	existing, err := n.Store.Get(ctx, operationID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return ProfileResult{}, err
	}
	if errors.Is(err, storage.ErrNotFound) {
		cmd := profiles.Command{OperationID: operationID, ProfileID: profileID, OwnerID: n.NodeID, Protocol: protocol, Kind: profiles.Create}
		envelope := []byte("import:" + actorID + ":" + profileID)
		if _, err := n.Service.Submit(ctx, cmd, envelope); err != nil {
			return ProfileResult{}, err
		}
	} else if existing.Command.ProfileID != profileID {
		// The stable operation ID already issued a profile; reuse it instead of
		// creating a duplicate.
		profileID = existing.Command.ProfileID
	}
	if op, err := n.Store.Get(ctx, operationID); err == nil && op.Status == storage.AcceptedLocally {
		if _, err := n.Service.Decide(ctx, operationID); err != nil {
			return ProfileResult{}, err
		}
	}
	reconciler := &runtime.Reconciler{Store: n.Store, Gate: n.Gate, Guard: n.Service}
	if err := reconciler.Reconcile(ctx, operationID); err != nil {
		return ProfileResult{}, err
	}
	op, err := n.Store.Get(ctx, operationID)
	if err != nil {
		return ProfileResult{}, err
	}
	return ProfileResult{ProfileID: op.Command.ProfileID, OperationID: operationID, Status: string(op.Status)}, nil
}
