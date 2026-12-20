package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

// RejectRevoked persists an authenticated, definitively revoked command on
// its Owner. This never undoes a decision or creates a runtime job.
func (s *Store) RejectRevoked(ctx context.Context, owner string, cmd profiles.Command, envelope []byte) error {
	if owner == "" || cmd.OwnerID != owner {
		return profiles.ErrNotOwner
	}
	digest, e := profiles.RejectionDigest(cmd, envelope)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(cmd)
	if e != nil {
		return e
	}
	decision, e := json.Marshal(Decision{Status: profiles.DecisionRejected, RejectionDigest: digest})
	if e != nil {
		return e
	}
	conn, e := s.db.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	if _, e = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); e != nil {
		return e
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var saved string
	var status Status
	var prior []byte
	e = conn.QueryRowContext(ctx, `SELECT o.command_json,o.status,s.envelope FROM operations o LEFT JOIN signed_commands s ON s.operation_id=o.operation_id WHERE o.operation_id=?`, cmd.OperationID).Scan(&saved, &status, &prior)
	switch {
	case errors.Is(e, sql.ErrNoRows):
		if _, e = conn.ExecContext(ctx, "INSERT INTO operations(operation_id,command_json,status) VALUES(?,?,?)", cmd.OperationID, string(raw), Rejected); e != nil {
			return e
		}
		if _, e = conn.ExecContext(ctx, "INSERT INTO signed_commands(operation_id,envelope) VALUES(?,?)", cmd.OperationID, envelope); e != nil {
			return e
		}
	case e != nil:
		return e
	default:
		var existing profiles.Command
		if json.Unmarshal([]byte(saved), &existing) != nil || existing != cmd {
			return ErrOperationIDReuse
		}
		previous, e := profiles.RejectionDigest(existing, prior)
		if e != nil || previous != digest {
			return ErrEnvelopeMismatch
		}
		if status == Rejected {
			return nil
		}
		if status != AcceptedLocally {
			return ErrDecisionMismatch
		}
		if _, e = conn.ExecContext(ctx, "UPDATE operations SET status=? WHERE operation_id=?", Rejected, cmd.OperationID); e != nil {
			return e
		}
	}
	if _, e = conn.ExecContext(ctx, "INSERT INTO decisions(operation_id,decision_json) VALUES(?,?)", cmd.OperationID, string(decision)); e != nil {
		return e
	}
	if e = transition(ctx, conn, cmd.OperationID, "decision", "Denied"); e != nil {
		return e
	}
	_, e = conn.ExecContext(ctx, "COMMIT")
	return e
}
