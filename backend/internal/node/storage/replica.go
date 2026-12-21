package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

var (
	ErrDecisionMismatch   = errors.New("owner decision does not match command or existing decision")
	ErrMissingPredecessor = errors.New("profile predecessor is not available")
)

// Rejected is a terminal Owner refusal, distinct from a version conflict.
const Rejected Status = "Rejected"

func validBinding(cmd profiles.Command, envelope []byte, decision Decision) bool {
	if decision.Status != profiles.DecisionRejected {
		return decision.RejectionDigest == ""
	}
	digest, err := profiles.RejectionDigest(cmd, envelope)
	return err == nil && decision.Profile == nil && decision.RejectionDigest == digest
}

// ImportDecision persists a decision previously authenticated as originating
// from ownerID. The caller must verify the decision's signature and trust
// before calling this method. The method does not create local runtime jobs.
func (s *Store) ImportDecision(ctx context.Context, ownerID, operationID string, decision Decision) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin import: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var commandJSON string
	var envelope []byte
	var previous Status
	err = conn.QueryRowContext(ctx, `SELECT o.command_json, o.status, s.envelope
		FROM operations o LEFT JOIN signed_commands s ON s.operation_id = o.operation_id
		WHERE o.operation_id = ?`, operationID).Scan(&commandJSON, &previous, &envelope)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read operation: %w", err)
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(commandJSON), &cmd); err != nil {
		return fmt.Errorf("decode command: %w", err)
	}
	if ownerID == "" || ownerID != cmd.OwnerID {
		return profiles.ErrNotOwner
	}
	if cmd.OperationID != operationID || !validBinding(cmd, envelope, decision) {
		return ErrDecisionMismatch
	}
	var saved string
	err = conn.QueryRowContext(ctx, "SELECT decision_json FROM decisions WHERE operation_id = ?", operationID).Scan(&saved)
	if err == nil {
		var existing Decision
		if err := json.Unmarshal([]byte(saved), &existing); err != nil {
			return fmt.Errorf("decode decision: %w", err)
		}
		if !equalDecisions(existing, decision) || (decision.Status == profiles.DecisionRejected && previous != Rejected) {
			return ErrDecisionMismatch
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read decision: %w", err)
	}

	status := Conflict
	switch decision.Status {
	case profiles.DecisionRejected:
		if previous != AcceptedLocally {
			return ErrDecisionMismatch
		}
		status = Rejected
	case DecisionConflict:
		if decision.Profile != nil {
			return ErrDecisionMismatch
		}
	case DecisionAccepted:
		if decision.Profile == nil {
			return ErrDecisionMismatch
		}
		var profileJSON string
		err := conn.QueryRowContext(ctx, "SELECT profile_json FROM profiles WHERE profile_id = ?", cmd.ProfileID).Scan(&profileJSON)
		var current *profiles.Profile
		if err == nil {
			current = &profiles.Profile{}
			if err := json.Unmarshal([]byte(profileJSON), current); err != nil {
				return fmt.Errorf("decode profile: %w", err)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read profile: %w", err)
		}
		if (current == nil && cmd.ExpectedVersion > 0) || (current != nil && current.Version < cmd.ExpectedVersion) {
			return ErrMissingPredecessor
		}
		expected, err := profiles.Decide(ownerID, current, cmd)
		if err != nil || expected != *decision.Profile {
			return ErrDecisionMismatch
		}
		encoded, err := json.Marshal(decision.Profile)
		if err != nil {
			return fmt.Errorf("encode profile: %w", err)
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO profiles (profile_id, profile_json) VALUES (?, ?)
			ON CONFLICT(profile_id) DO UPDATE SET profile_json = excluded.profile_json`, cmd.ProfileID, string(encoded))
		if err != nil {
			return fmt.Errorf("write profile: %w", err)
		}
		if err := upsertProfileMetadata(ctx, conn, cmd); err != nil {
			return err
		}
		status = Applying
	default:
		return ErrDecisionMismatch
	}
	encoded, err := json.Marshal(decision)
	if err != nil {
		return fmt.Errorf("encode decision: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO decisions (operation_id, decision_json) VALUES (?, ?)", operationID, string(encoded)); err != nil {
		return fmt.Errorf("write decision: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE operations SET status = ? WHERE operation_id = ?", status, operationID); err != nil {
		return fmt.Errorf("update operation: %w", err)
	}
	if err := transition(ctx, conn, operationID, "import-decision", status); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	return nil
}

func equalDecisions(a, b Decision) bool {
	if a.RejectionDigest != b.RejectionDigest || a.Status != b.Status || (a.Profile == nil) != (b.Profile == nil) {
		return false
	}
	return a.Profile == nil || *a.Profile == *b.Profile
}

func (s *Store) Profile(ctx context.Context, profileID string) (profiles.Profile, error) {
	var encoded string
	err := s.db.QueryRowContext(ctx, "SELECT profile_json FROM profiles WHERE profile_id = ?", profileID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return profiles.Profile{}, ErrNotFound
	}
	if err != nil {
		return profiles.Profile{}, fmt.Errorf("read profile: %w", err)
	}
	var profile profiles.Profile
	if err := json.Unmarshal([]byte(encoded), &profile); err != nil {
		return profiles.Profile{}, fmt.Errorf("decode profile: %w", err)
	}
	return profile, nil
}

var ErrLocalRuntimeJob = errors.New("cannot import confirmation for a local runtime job")

// ImportRuntimeConfirmation records an observation authenticated as coming
// from the Owner. The caller must verify its signature and trust separately.
// This records a historical operation result, not live runtime health.
func (s *Store) ImportRuntimeConfirmation(ctx context.Context, ownerID, operationID string, observed profiles.Profile) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin confirmation import: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var commandJSON, decisionJSON string
	var status Status
	err = conn.QueryRowContext(ctx, `SELECT o.command_json, o.status, d.decision_json
		FROM operations AS o JOIN decisions AS d ON d.operation_id = o.operation_id
		WHERE o.operation_id = ?`, operationID).Scan(&commandJSON, &status, &decisionJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read operation decision: %w", err)
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(commandJSON), &cmd); err != nil {
		return fmt.Errorf("decode command: %w", err)
	}
	if ownerID == "" || ownerID != cmd.OwnerID {
		return profiles.ErrNotOwner
	}
	var decision Decision
	if err := json.Unmarshal([]byte(decisionJSON), &decision); err != nil {
		return fmt.Errorf("decode decision: %w", err)
	}
	if decision.Status != DecisionAccepted || decision.Profile == nil || *decision.Profile != observed {
		return ErrDecisionMismatch
	}
	var hasJob int
	if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runtime_jobs WHERE operation_id = ?)", operationID).Scan(&hasJob); err != nil {
		return fmt.Errorf("read local job: %w", err)
	}
	if hasJob != 0 {
		return ErrLocalRuntimeJob
	}
	var savedOwner, savedProfile string
	err = conn.QueryRowContext(ctx, "SELECT owner_id, profile_json FROM remote_observations WHERE operation_id = ?", operationID).Scan(&savedOwner, &savedProfile)
	if err == nil {
		var existing profiles.Profile
		if err := json.Unmarshal([]byte(savedProfile), &existing); err != nil {
			return fmt.Errorf("decode observation: %w", err)
		}
		if savedOwner != ownerID || existing != observed || status != Applied {
			return ErrDecisionMismatch
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read remote observation: %w", err)
	}
	if status != Applying {
		return ErrDecisionMismatch
	}
	encoded, err := json.Marshal(observed)
	if err != nil {
		return fmt.Errorf("encode observation: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO remote_observations (operation_id, owner_id, profile_json) VALUES (?, ?, ?)", operationID, ownerID, string(encoded)); err != nil {
		return fmt.Errorf("write remote observation: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE operations SET status = ? WHERE operation_id = ?", Applied, operationID); err != nil {
		return fmt.Errorf("update operation: %w", err)
	}
	if err := transition(ctx, conn, operationID, "import-runtime", Applied); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit confirmation import: %w", err)
	}
	return nil
}
