package trust

import (
	"context"
	"errors"
	"fmt"
)

// SignedEvent is a source-local cursor paired with an authority-signed event.
type SignedEvent struct {
	Cursor   int64
	Envelope string
}

type EventSource interface {
	ListSignedEvents(context.Context, int64, int) ([]SignedEvent, error)
}

type EventReceiver interface {
	ApplySigned(context.Context, string) error
}

// ListSignedEvents exposes the append-only signed history in local insertion
// order. Cursors are local to this database and are not cluster-wide versions.
func (r *SignedRegistry) ListSignedEvents(ctx context.Context, after int64, limit int) ([]SignedEvent, error) {
	if after < 0 || limit < 1 || limit > 1000 {
		return nil, errors.New("invalid event page")
	}
	rows, err := r.db.QueryContext(ctx, "SELECT sequence, event_jws FROM trust_events WHERE sequence > ? ORDER BY sequence LIMIT ?", after, limit)
	if err != nil {
		return nil, fmt.Errorf("list signed grant events: %w", err)
	}
	defer rows.Close()
	var events []SignedEvent
	for rows.Next() {
		var event SignedEvent
		if err := rows.Scan(&event.Cursor, &event.Envelope); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

// SyncEvents verifies and applies one page through the receiver. The returned
// cursor advances only past applied events. Zero means the scan is complete;
// a new scan should start at zero to tolerate retries and source restoration.
// A page itself does not prove that the source has delivered all events.
func SyncEvents(ctx context.Context, source EventSource, receiver EventReceiver, after int64, limit int) (int64, error) {
	if source == nil || receiver == nil || after < 0 || limit < 1 || limit > 1000 {
		return after, errors.New("invalid sync request")
	}
	events, err := source.ListSignedEvents(ctx, after, limit)
	if err != nil {
		return after, err
	}
	if len(events) > limit {
		return after, errors.New("event source exceeded page limit")
	}
	if len(events) == 0 {
		return 0, nil
	}
	cursor := after
	for _, event := range events {
		if event.Cursor <= cursor {
			return cursor, errors.New("event cursors are not strictly increasing")
		}
		if err := receiver.ApplySigned(ctx, event.Envelope); err != nil {
			return cursor, fmt.Errorf("apply signed event: %w", err)
		}
		cursor = event.Cursor
	}
	return cursor, nil
}
