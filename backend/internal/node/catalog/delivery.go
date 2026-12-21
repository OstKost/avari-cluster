package catalog

import (
	"context"
	"database/sql"
)

type PendingIntent struct {
	Operation string
	Envelope  []byte
}

// PendingForOwner exposes a bounded page for the authenticated current
// Catalog Owner. The transport must derive owner from the peer certificate.
func (c *Catalog) PendingForOwner(ctx context.Context, owner, after string, limit int) ([]PendingIntent, error) {
	if limit < 1 || limit > 32 {
		return nil, ErrInvalid
	}
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	current, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return nil, err
	}
	if current != owner {
		return nil, ErrEpoch
	}
	rows, err := tx.QueryContext(ctx, `SELECT operation,envelope FROM catalog_commands
 WHERE owner=? AND epoch=? AND status='AcceptedLocally' AND operation>?
 ORDER BY operation LIMIT ?`, owner, epoch, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []PendingIntent
	for rows.Next() {
		var item PendingIntent
		if err := rows.Scan(&item.Operation, &item.Envelope); err != nil {
			return nil, err
		}
		pending = append(pending, item)
	}
	return pending, rows.Err()
}
