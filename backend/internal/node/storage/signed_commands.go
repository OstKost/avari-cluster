package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

var (
	ErrMissingEnvelope  = errors.New("operation has no signed envelope")
	ErrEnvelopeMismatch = profiles.ErrEnvelopeMismatch
)

// AcceptSigned atomically persists an already verified command and its public
// signed envelope. The envelope must contain no private keys or VPN credentials.
// The caller must independently verify it on every request.
func (s *Store) AcceptSigned(ctx context.Context, cmd profiles.Command, envelope []byte) (bool, error) {
	return s.AcceptVerified(ctx, cmd, envelope, [32]byte{})
}

func (s *Store) AcceptVerified(ctx context.Context, cmd profiles.Command, envelope []byte, actor [32]byte) (bool, error) {
	if len(envelope) == 0 || len(envelope) > 65536 {
		return false, profiles.ErrInvalid
	}
	fingerprint := ""
	if actor != [32]byte{} {
		fingerprint = hex.EncodeToString(actor[:])
	}
	return s.accept(ctx, cmd, envelope, fingerprint)
}

func (s *Store) accept(ctx context.Context, cmd profiles.Command, envelope []byte, actor string) (bool, error) {
	if err := cmd.Validate(); err != nil {
		return false, err
	}
	encoded, err := json.Marshal(cmd)
	if err != nil {
		return false, err
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return false, fmt.Errorf("begin acceptance: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	result, err := conn.ExecContext(ctx, `INSERT INTO operations (operation_id, command_json, status)
		VALUES (?, ?, ?) ON CONFLICT(operation_id) DO NOTHING`, cmd.OperationID, string(encoded), AcceptedLocally)
	if err != nil {
		return false, fmt.Errorf("accept command: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count == 0 {
		var existingJSON string
		var saved []byte
		err := conn.QueryRowContext(ctx, `SELECT o.command_json, s.envelope FROM operations o
			LEFT JOIN signed_commands s ON s.operation_id = o.operation_id WHERE o.operation_id = ?`, cmd.OperationID).Scan(&existingJSON, &saved)
		if err != nil {
			return false, fmt.Errorf("read existing operation: %w", err)
		}
		var existing profiles.Command
		if err := json.Unmarshal([]byte(existingJSON), &existing); err != nil {
			return false, err
		}
		if existing != cmd {
			return false, ErrOperationIDReuse
		}
		if envelope == nil {
			return false, nil
		}
		if len(saved) == 0 {
			return false, ErrMissingEnvelope
		}
		if !bytes.Equal(saved, envelope) {
			return false, ErrEnvelopeMismatch
		}
		return false, nil
	}
	if envelope != nil {
		if _, err := conn.ExecContext(ctx, "INSERT INTO signed_commands (operation_id, envelope) VALUES (?, ?)", cmd.OperationID, envelope); err != nil {
			return false, fmt.Errorf("store signed envelope: %w", err)
		}
	}
	if err := record(ctx, conn, cmd, actor, "admission", string(AcceptedLocally)); err != nil {
		return false, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return false, fmt.Errorf("commit acceptance: %w", err)
	}
	return true, nil
}

func (s *Store) SignedCommand(ctx context.Context, operationID string) (profiles.Command, []byte, error) {
	var encoded string
	var envelope []byte
	err := s.db.QueryRowContext(ctx, `SELECT o.command_json, s.envelope FROM operations o
		LEFT JOIN signed_commands s ON s.operation_id = o.operation_id WHERE o.operation_id = ?`, operationID).Scan(&encoded, &envelope)
	if errors.Is(err, sql.ErrNoRows) {
		return profiles.Command{}, nil, ErrNotFound
	}
	if err != nil {
		return profiles.Command{}, nil, fmt.Errorf("read signed operation: %w", err)
	}
	if len(envelope) == 0 {
		return profiles.Command{}, nil, ErrMissingEnvelope
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(encoded), &cmd); err != nil {
		return profiles.Command{}, nil, fmt.Errorf("decode command: %w", err)
	}
	return cmd, envelope, nil
}

// ListPending returns signed commands for one owner in local acceptance order.
func (s *Store) ListPending(ctx context.Context, owner string, after int64, limit int) ([]commands.PendingCommand, error) {
	if owner == "" || after < 0 || limit < 1 || limit > 1000 {
		return nil, errors.New("invalid pending command page")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.rowid, o.command_json, s.envelope
		FROM operations o JOIN signed_commands s ON s.operation_id = o.operation_id
		WHERE o.status = ? AND o.rowid > ? AND json_extract(o.command_json, '$.OwnerID') = ?
		ORDER BY o.rowid LIMIT ?`, AcceptedLocally, after, owner, limit)
	if err != nil {
		return nil, fmt.Errorf("list pending commands: %w", err)
	}
	defer rows.Close()
	var result []commands.PendingCommand
	for rows.Next() {
		var item commands.PendingCommand
		var encoded string
		if err := rows.Scan(&item.Cursor, &encoded, &item.Envelope); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(encoded), &item.Command); err != nil {
			return nil, fmt.Errorf("decode pending command: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// ListAwaitingResults returns locally accepted remote-owner operations that
// still need the Owner decision or a runtime confirmation.
func (s *Store) ListAwaitingResults(ctx context.Context, owner string, after int64, limit int) ([]commands.AwaitingResult, error) {
	if owner == "" || after < 0 || limit < 1 || limit > 1000 {
		return nil, errors.New("invalid result page")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.rowid,o.operation_id FROM operations o
		JOIN signed_commands s ON s.operation_id=o.operation_id
		LEFT JOIN runtime_jobs j ON j.operation_id=o.operation_id
		WHERE o.status IN (?, ?) AND j.operation_id IS NULL AND o.rowid>? AND json_extract(o.command_json,'$.OwnerID')=?
		ORDER BY o.rowid LIMIT ?`, AcceptedLocally, Applying, after, owner, limit)
	if err != nil {
		return nil, fmt.Errorf("list awaiting results: %w", err)
	}
	defer rows.Close()
	var items []commands.AwaitingResult
	for rows.Next() {
		var item commands.AwaitingResult
		if err := rows.Scan(&item.Cursor, &item.OperationID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
