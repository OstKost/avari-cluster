package catalog

import (
	"context"
	"database/sql"
	"errors"
)

// SessionList returns the catalog page for an authenticated Web Admin
// session, using the current assignment and local/replica projection.
func (c *Catalog) SessionList(ctx context.Context, after string, limit int) (Page, error) {
	owner, epoch, err := c.Current(ctx)
	if err != nil {
		return Page{}, err
	}
	return c.List(ctx, ReadScope{Cluster: c.cluster, Owner: owner, Epoch: epoch, All: true}, after, limit)
}

func (c *Catalog) SessionGet(ctx context.Context, id string) (Detail, error) {
	owner, epoch, err := c.Current(ctx)
	if err != nil {
		return Detail{}, err
	}
	return c.Get(ctx, ReadScope{Cluster: c.cluster, Owner: owner, Epoch: epoch, All: true}, id)
}

// SessionApply executes a catalog create/rename/delete command authorized by
// an authenticated session grant v3 on the current Owner and records an
// Applied receipt compatible with GET /api/v1/operations/{id}?kind=catalog.
func (c *Catalog) SessionApply(ctx context.Context, epoch int64, op, action, id, name string, expected int64) (User, error) {
	if !valid(op) || epoch < 1 {
		return User{}, ErrInvalid
	}
	tx, err := c.write(ctx, epoch)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var status, userID string
	var version int64
	err = tx.QueryRowContext(ctx, "SELECT status,user_id,version FROM catalog_commands WHERE operation=?", op).Scan(&status, &userID, &version)
	if err == nil {
		if status == "Applied" && userID != "" {
			var u User
			err := tx.QueryRowContext(ctx, "SELECT id,name,version FROM catalog_users WHERE id=?", userID).Scan(&u.ID, &u.Name, &u.Version)
			if err != nil {
				return User{}, err
			}
			return u, nil
		}
		return User{}, ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	var u User
	switch action {
	case "create":
		if !valid(name) {
			return User{}, ErrInvalid
		}
		u, err = mutateTx(ctx, tx, op, User{Name: name, Version: 1})
	case "rename":
		if !valid(id) || !valid(name) || expected < 1 || expected == 1<<63-1 {
			return User{}, ErrInvalid
		}
		u, err = mutateTx(ctx, tx, op, User{ID: id, Name: name, Version: expected + 1})
	case "delete":
		if !valid(id) || expected < 1 || expected == 1<<63-1 {
			return User{}, ErrInvalid
		}
		u, err = mutateTx(ctx, tx, op, User{ID: id, Name: "", Version: expected + 1})
	default:
		return User{}, ErrInvalid
	}
	if err != nil {
		return User{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_commands(operation,owner,epoch,envelope,status,user_id,version)
		VALUES(?,?,?,?,?,?,?)`, op, c.node, epoch, []byte("avari-session-command-v1"), "Applied", u.ID, u.Version); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

// SessionScope builds the full read scope for the current assignment. The
// caller must authorize the session role before using it.
func (c *Catalog) SessionScope(ctx context.Context) (ReadScope, error) {
	owner, epoch, err := c.Current(ctx)
	if err != nil {
		return ReadScope{}, err
	}
	return ReadScope{Cluster: c.cluster, Owner: owner, Epoch: epoch, All: true}, nil
}
