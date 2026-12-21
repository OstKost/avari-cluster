package catalog

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type Decision struct {
	Status, ID string
	Version    int64
}

// AcceptSigned persists intent only. No user row is changed on admission.
func (c *Catalog) AcceptSigned(ctx context.Context, expected trust.CatalogCommand, envelope []byte) error {
	return c.accept(ctx, &expected, envelope)
}

// AcceptForwarded admits the original signed intent only at its designated Owner.
func (c *Catalog) AcceptForwarded(ctx context.Context, envelope []byte) error {
	return c.accept(ctx, nil, envelope)
}

func (c *Catalog) accept(ctx context.Context, expected *trust.CatalogCommand, envelope []byte) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cmd, err := trust.VerifyCatalogCommand(ctx, tx, c.cluster, c.operator, envelope)
	if err != nil {
		return err
	}
	if err := trust.CheckCatalogMember(ctx, tx, c.node); err != nil {
		return err
	}
	if expected != nil && cmd != *expected || expected == nil && cmd.Owner != c.node {
		return trust.ErrUnauthorized
	}
	owner, epoch, err := c.assignment(ctx, tx)
	if err != nil {
		return err
	}
	if cmd.Owner != owner || cmd.Epoch != epoch {
		return ErrEpoch
	}
	var saved []byte
	err = tx.QueryRowContext(ctx, "SELECT envelope FROM catalog_commands WHERE operation=?", cmd.Operation).Scan(&saved)
	if err == nil {
		if !bytes.Equal(saved, envelope) {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO catalog_commands(operation,owner,epoch,envelope,status)
 SELECT ?,?,?,?,'AcceptedLocally' WHERE NOT EXISTS(SELECT 1 FROM catalog_edits WHERE operation=?)`, cmd.Operation, owner, epoch, envelope, cmd.Operation)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

// Decide reauthenticates the durable envelope at the Owner. Mutation,
// idempotency receipt and terminal status share one transaction.
func (c *Catalog) Decide(ctx context.Context, op string) (Decision, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return Decision{}, err
	}
	defer tx.Rollback()
	var result Decision
	var owner string
	var epoch int64
	var envelope []byte
	err = tx.QueryRowContext(ctx, "SELECT owner,epoch,envelope,status,user_id,version FROM catalog_commands WHERE operation=?", op).Scan(&owner, &epoch, &envelope, &result.Status, &result.ID, &result.Version)
	if err != nil {
		return Decision{}, err
	}
	current, n, err := c.assignment(ctx, tx)
	if err != nil {
		return Decision{}, err
	}
	if current != owner || owner != c.node || epoch != n {
		return Decision{}, ErrEpoch
	}
	ready, err := ownerReady(ctx, tx, owner, epoch)
	if err != nil {
		return Decision{}, err
	}
	if !ready {
		return Decision{}, ErrEpoch
	}
	if result.Status != "AcceptedLocally" {
		return result, nil
	}
	cmd, err := trust.VerifyCatalogCommand(ctx, tx, c.cluster, c.operator, envelope)
	revoked := errors.Is(err, trust.ErrCatalogRevoked)
	if err != nil && !revoked {
		return Decision{}, err
	}
	if cmd.Operation != op || cmd.Owner != owner || cmd.Epoch != epoch {
		return Decision{}, trust.ErrUnauthorized
	}
	if revoked {
		result = Decision{Status: "Rejected"}
	} else {
		u, err := mutateTx(ctx, tx, op, User{ID: cmd.User, Name: cmd.Name, Version: cmd.Expected + 1})
		switch {
		case errors.Is(err, ErrConflict):
			result = Decision{Status: "Conflict"}
		case err != nil:
			return Decision{}, err
		default:
			result = Decision{"Applied", u.ID, u.Version}
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE catalog_commands SET status=?,user_id=?,version=? WHERE operation=?", result.Status, result.ID, result.Version, op); err != nil {
		return Decision{}, err
	}
	if err := tx.Commit(); err != nil {
		return Decision{}, err
	}
	return result, nil
}

// Operation returns the local receipt without exposing the signed envelope.
// The transport must authorize this lookup independently.
func (c *Catalog) Operation(ctx context.Context, op string) (Decision, error) {
	var result Decision
	err := c.db.QueryRowContext(ctx, "SELECT status,user_id,version FROM catalog_commands WHERE operation=?", op).Scan(&result.Status, &result.ID, &result.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Decision{}, ErrNotFound
	}
	return result, err
}
