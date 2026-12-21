package catalog

import (
	"context"
	"database/sql"
	"time"
)

type PendingIntent struct {
	Operation string
	Envelope  []byte
}

// PendingForOwner exposes a bounded page for the authenticated current
// Catalog Owner. The transport must derive owner from the peer certificate.
func (c *Catalog) PendingForOwner(ctx context.Context, owner, after string, limit int) ([]PendingIntent, error) {
	items, _, err := c.PendingWindow(ctx, owner, after, 0, limit)
	return items, err
}

func (c *Catalog) PendingWindow(ctx context.Context, owner, after string, through int64, limit int) ([]PendingIntent, int64, error) {
	if limit < 1 || limit > 32 || through < 0 {
		return nil, 0, ErrInvalid
	}
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	current, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return nil, 0, err
	}
	if current != owner {
		return nil, 0, ErrEpoch
	}
	if through == 0 {
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(rowid),0) FROM catalog_commands").Scan(&through); err != nil {
			return nil, 0, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT operation,envelope FROM catalog_commands
 WHERE owner=? AND epoch=? AND status='AcceptedLocally' AND operation>? AND rowid<=?
 ORDER BY operation LIMIT ?`, owner, epoch, after, through, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var pending []PendingIntent
	for rows.Next() {
		var item PendingIntent
		if err := rows.Scan(&item.Operation, &item.Envelope); err != nil {
			return nil, 0, err
		}
		pending = append(pending, item)
	}
	return pending, through, rows.Err()
}

type IntentSource interface {
	ListCatalogIntents(context.Context, string, int64) ([]PendingIntent, int64, error)
}

// Pull fetches one page per peer per cycle. A completed scan restarts so
// newly admitted commands behind the cursor and retryable grants can converge.
func (c *Catalog) Pull(ctx context.Context, interval time.Duration, peers []IntentSource, onError func(error)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	cursors := make([]string, len(peers))
	windows := make([]int64, len(peers))
	var lastEpoch int64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		owner, epoch, err := c.Current(ctx)
		if err != nil || owner != c.node {
			continue
		}
		if epoch != lastEpoch {
			clear(cursors)
			clear(windows)
			lastEpoch = epoch
		}
		for i, source := range peers {
			call, cancel := context.WithTimeout(ctx, 2*time.Second)
			items, through, err := source.ListCatalogIntents(call, cursors[i], windows[i])
			cancel()
			if err != nil {
				if ctx.Err() == nil && onError != nil {
					onError(err)
				}
				continue
			}
			if len(items) == 0 {
				cursors[i] = ""
				windows[i] = 0
				continue
			}
			windows[i] = through
			for _, item := range items {
				if ctx.Err() != nil {
					return nil
				}
				if err := c.AcceptForwarded(ctx, item.Envelope); err != nil && onError != nil {
					onError(err)
				}
				cursors[i] = item.Operation
			}
		}
	}
}
