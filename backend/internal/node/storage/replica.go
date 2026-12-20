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
	err = conn.QueryRowContext(ctx, "SELECT command_json FROM operations WHERE operation_id = ?", operationID).Scan(&commandJSON)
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
	var saved string
	err = conn.QueryRowContext(ctx, "SELECT decision_json FROM decisions WHERE operation_id = ?", operationID).Scan(&saved)
	if err == nil {
		var existing Decision
		if err := json.Unmarshal([]byte(saved), &existing); err != nil {
			return fmt.Errorf("decode decision: %w", err)
		}
		if !equalDecisions(existing, decision) {
			return ErrDecisionMismatch
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read decision: %w", err)
	}

	if decision.Status != profiles.DecisionRejected && decision.RejectionDigest != "" {
		return ErrDecisionMismatch
	}
	status := Conflict
	switch decision.Status {
	case profiles.DecisionRejected:
		if decision.Profile != nil {
			return ErrDecisionMismatch
		}
		var envelope []byte
		if err := conn.QueryRowContext(ctx, "SELECT envelope FROM signed_commands WHERE operation_id=?", operationID).Scan(&envelope); err != nil {
			return err
		}
		digest, err := profiles.RejectionDigest(cmd, envelope)
		if err != nil || decision.RejectionDigest != digest {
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
		var snapshot *profiles.Profile
		var raw string
		err = conn.QueryRowContext(ctx, "SELECT data FROM confirmed_remote WHERE owner=? AND id=?", ownerID, cmd.ProfileID).Scan(&raw)
		if err == nil {
			snapshot = &profiles.Profile{}
			if err := json.Unmarshal([]byte(raw), snapshot); err != nil {
				return fmt.Errorf("decode confirmed profile: %w", err)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read confirmed profile: %w", err)
		}
		historical, err := validateTransition(cmd, current, snapshot, *decision.Profile)
		if err != nil {
			return err
		}
		status = Applying
		if historical {
			// Persist the signed operation's history without rolling back state.
			break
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

// validateTransition returns true when a later state already supersedes the
// signed decision. Snapshots can compact away both a result and its predecessor.
func validateTransition(cmd profiles.Command, current, snapshot *profiles.Profile, result profiles.Profile) (bool, error) {
	// Exact operation retries were handled by the decisions lookup. A
	// different operation cannot claim an already recorded desired version.
	if !result.ValidRotation() || current != nil && current.Version == result.Version {
		return false, ErrDecisionMismatch
	}
	historical := false
	var before *profiles.Profile
	compacted := false
	for _, known := range []*profiles.Profile{current, snapshot} {
		if known == nil {
			continue
		}
		if (known.Version < result.Version && !result.RotationFollows(*known)) ||
			(known.Version > result.Version && !known.RotationFollows(result)) ||
			known.OwnerID != cmd.OwnerID || known.ID != cmd.ProfileID || known.Protocol != result.Protocol ||
			(known.Version == result.Version && *known != result) ||
			(known.Revoked && known.Version < result.Version) ||
			(result.Revoked && known.Version > result.Version) {
			return false, ErrDecisionMismatch
		}
		if known.Version > result.Version {
			historical = true
		}
		if known.Version >= result.Version {
			compacted = true
		}
		if known.Version == cmd.ExpectedVersion {
			before = known
		}
	}
	if cmd.Kind != profiles.Create && before == nil {
		if !compacted {
			return false, ErrMissingPredecessor
		}
		// Reconstruct only fields required by Decide. A rotation overwrites
		// the previous marker, whose exact value is lost to compaction.
		switch cmd.Kind {
		case profiles.Block, profiles.Revoke, profiles.Unblock, profiles.Rotate:
			if cmd.Kind == profiles.Unblock && cmd.ExpectedVersion < 2 {
				return false, ErrDecisionMismatch
			}
			previousRotation := result.RotatedAt
			if cmd.Kind == profiles.Rotate {
				previousRotation = 0
			}
			before = &profiles.Profile{RotatedAt: previousRotation, ID: cmd.ProfileID, OwnerID: cmd.OwnerID, Protocol: result.Protocol, Version: cmd.ExpectedVersion, Blocked: cmd.Kind == profiles.Unblock}
		default:
			return false, ErrDecisionMismatch
		}
	}
	if before != nil && !before.ValidRotation() {
		return false, ErrDecisionMismatch
	}
	expected, err := profiles.Decide(cmd.OwnerID, before, cmd)
	if err != nil || expected != result {
		return false, ErrDecisionMismatch
	}
	return historical, nil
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
	return s.importRuntimeResult(ctx, ownerID, operationID, observed, Applied)
}
func (s *Store) ImportRuntimeFailure(ctx context.Context, ownerID, operationID string, p profiles.Profile) error {
	return s.importRuntimeResult(ctx, ownerID, operationID, p, Failed)
}
func (s *Store) importRuntimeResult(ctx context.Context, ownerID, operationID string, observed profiles.Profile, outcome Status) error {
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
	if outcome == Failed {
		if status == Failed {
			return nil
		}
		if status != Applying {
			return ErrDecisionMismatch
		}
		if _, err := conn.ExecContext(ctx, "UPDATE operations SET status=? WHERE operation_id=?", Failed, operationID); err != nil {
			return err
		}
		if err := transition(ctx, conn, operationID, "import-runtime", Failed); err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, "COMMIT")
		return err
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
