package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// Run processes durable local commands for the current Catalog Owner.
// A cursor lets later commands progress even if an earlier grant is unavailable.
func (c *Catalog) Run(ctx context.Context, interval time.Duration, onError func(error)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	after := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			next, err := c.processPage(ctx, after)
			after = next
			if err != nil && ctx.Err() == nil && onError != nil {
				onError(err)
			}
		}
	}
}

func (c *Catalog) processPage(ctx context.Context, after string) (string, error) {
	owner, epoch, err := c.Current(ctx)
	if errors.Is(err, ErrEpoch) || errors.Is(err, trust.ErrUnauthorized) {
		return "", nil
	}
	if err != nil || owner != c.node {
		return "", err
	}
	rows, err := c.db.QueryContext(ctx, `SELECT operation FROM catalog_commands
 WHERE owner=? AND epoch=? AND status='AcceptedLocally' AND operation>?
 ORDER BY operation LIMIT 32`, owner, epoch, after)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if err := rows.Close(); err != nil {
		return "", err
	}
	var failures error
	for _, id := range ids {
		if _, err := c.Decide(ctx, id); err != nil && !errors.Is(err, ErrEpoch) && !errors.Is(err, trust.ErrUnauthorized) {
			failures = errors.Join(failures, err)
		}
	}
	if len(ids) < 32 {
		return "", failures
	}
	return ids[len(ids)-1], failures
}
