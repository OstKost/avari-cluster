package catalog

import (
	"context"
	"database/sql"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

var ErrEpoch = errors.New("catalog owner epoch mismatch")

// ApplyEpoch installs an operator decision. The operator must fence the
// previous writer and reconcile state before signing a transfer.
func (c *Catalog) ApplyEpoch(ctx context.Context, token string) error {
	owner, n, err := trust.VerifyCatalogEpoch(token, c.cluster, c.operator)
	if err != nil || !valid(owner) {
		return errors.Join(ErrEpoch, trust.ErrUnauthorized)
	}
	res, err := c.db.ExecContext(ctx, `INSERT INTO catalog_epoch(singleton,cluster,operator,epoch,token)
 VALUES(1,?,?,?,?) ON CONFLICT(singleton) DO UPDATE SET epoch=excluded.epoch,token=excluded.token
 WHERE cluster=excluded.cluster AND operator=excluded.operator AND
 (epoch<excluded.epoch OR (epoch=excluded.epoch AND token=excluded.token))`, c.cluster, []byte(c.operator), n, token)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrEpoch
	}
	return nil
}

// write checks the signed assignment inside the mutation transaction.
// SQLite cannot promote a stale read snapshot to a writer.
func (c *Catalog) write(ctx context.Context, expected int64) (*sql.Tx, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	owner, n, err := c.assignment(ctx, tx)
	if err != nil || owner != c.node || n != expected {
		tx.Rollback()
		if err != nil {
			return nil, err
		}
		return nil, ErrEpoch
	}
	return tx, nil
}

// Current returns only a verified assignment to a currently enrolled node.
func (c *Catalog) Current(ctx context.Context) (string, int64, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	return c.assignment(ctx, tx)
}

func (c *Catalog) assignment(ctx context.Context, tx *sql.Tx) (string, int64, error) {
	var token string
	var epoch int64
	err := tx.QueryRowContext(ctx, "SELECT token,epoch FROM catalog_epoch WHERE singleton=1 AND cluster=? AND operator=?", c.cluster, []byte(c.operator)).Scan(&token, &epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrEpoch
	}
	if err != nil {
		return "", 0, err
	}
	owner, n, err := trust.VerifyCatalogEpoch(token, c.cluster, c.operator)
	if err != nil || n != epoch {
		return "", 0, ErrEpoch
	}
	if err := trust.CheckCatalogMember(ctx, tx, owner); err != nil {
		return "", 0, err
	}
	return owner, n, nil
}
