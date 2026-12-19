package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type PendingCommand struct {
	Cursor   int64
	Command  profiles.Command
	Envelope []byte
}

type AwaitingResult struct {
	Cursor      int64
	OperationID string
}

type PendingSource interface {
	ListPending(context.Context, string, int64, int) ([]PendingCommand, error)
}

type PendingReceiver interface {
	Submit(context.Context, profiles.Command, []byte) (bool, error)
	Decide(context.Context, string) (profiles.Decision, error)
}

// SyncPending delivers a page of signed commands to the specified owner. The
// receiver independently verifies each command at acceptance and decision.
// A zero cursor means the scan ended; starting at zero safely retries delivery.
func SyncPending(ctx context.Context, source PendingSource, receiver PendingReceiver, owner string, after int64, limit int) (int64, error) {
	if source == nil || receiver == nil || owner == "" || after < 0 || limit < 1 || limit > 1000 {
		return after, errors.New("invalid pending command scan")
	}
	page, err := source.ListPending(ctx, owner, after, limit)
	if err != nil {
		return after, err
	}
	if len(page) > limit {
		return after, errors.New("pending command page exceeds limit")
	}
	if len(page) == 0 {
		return 0, nil
	}
	cursor := after
	for _, item := range page {
		if item.Cursor <= cursor || item.Command.OwnerID != owner || item.Command.Validate() != nil || len(item.Envelope) == 0 || len(item.Envelope) > 65536 {
			return cursor, errors.New("invalid pending command page")
		}
		if _, err := receiver.Submit(ctx, item.Command, item.Envelope); err != nil {
			return cursor, fmt.Errorf("accept pending command: %w", err)
		}
		if _, err := receiver.Decide(ctx, item.Command.OperationID); err != nil {
			return cursor, fmt.Errorf("decide pending command: %w", err)
		}
		cursor = item.Cursor
	}
	return cursor, nil
}
