package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
)

type Decision = profiles.Decision
type DecisionStatus = profiles.DecisionStatus

const (
	DecisionAccepted = profiles.DecisionAccepted
	DecisionConflict = profiles.DecisionConflict
)

type Job = runtime.Job

const JobPending = runtime.JobPending

// Decide records an Owner decision and its runtime job in a single transaction.
// The caller must independently verify command authorization and trust before
// calling it, including on retries. This method does not execute the runtime job.
func (s *Store) Decide(ctx context.Context, nodeID, operationID string) (Decision, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return Decision{}, fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Decision{}, fmt.Errorf("begin owner decision: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")

	var commandJSON string
	err = conn.QueryRowContext(ctx, "SELECT command_json FROM operations WHERE operation_id = ?", operationID).Scan(&commandJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return Decision{}, ErrNotFound
	}
	if err != nil {
		return Decision{}, fmt.Errorf("read command: %w", err)
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(commandJSON), &cmd); err != nil {
		return Decision{}, fmt.Errorf("decode command: %w", err)
	}
	if nodeID == "" {
		return Decision{}, profiles.ErrInvalid
	}
	if nodeID != cmd.OwnerID {
		return Decision{}, profiles.ErrNotOwner
	}

	var saved string
	err = conn.QueryRowContext(ctx, "SELECT decision_json FROM decisions WHERE operation_id = ?", operationID).Scan(&saved)
	if err == nil {
		var decision Decision
		if err := json.Unmarshal([]byte(saved), &decision); err != nil {
			return Decision{}, fmt.Errorf("decode decision: %w", err)
		}
		return decision, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Decision{}, fmt.Errorf("read decision: %w", err)
	}

	var existingJSON string
	err = conn.QueryRowContext(ctx, "SELECT profile_json FROM profiles WHERE profile_id = ?", cmd.ProfileID).Scan(&existingJSON)
	var current *profiles.Profile
	if err == nil {
		current = &profiles.Profile{}
		if err := json.Unmarshal([]byte(existingJSON), current); err != nil {
			return Decision{}, fmt.Errorf("decode profile: %w", err)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Decision{}, fmt.Errorf("read profile: %w", err)
	}

	next, err := profiles.Decide(nodeID, current, cmd)
	if err == nil && current != nil {
		var failed bool
		if e := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runtime_jobs WHERE status='Failed' AND json_extract(profile_json,'$.ID')=?)`, cmd.ProfileID).Scan(&failed); e != nil {
			return Decision{}, e
		}
		if failed {
			err = profiles.ErrConflict
		}
	}
	decision := Decision{Status: DecisionAccepted, Profile: &next}
	operationStatus := Applying
	if errors.Is(err, profiles.ErrConflict) {
		decision = Decision{Status: DecisionConflict}
		operationStatus = Conflict
	} else if err != nil {
		return Decision{}, err
	}
	encoded, err := json.Marshal(decision)
	if err != nil {
		return Decision{}, fmt.Errorf("encode decision: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO decisions (operation_id, decision_json) VALUES (?, ?)", operationID, string(encoded)); err != nil {
		return Decision{}, fmt.Errorf("write decision: %w", err)
	}
	if decision.Profile != nil {
		profileJSON, err := json.Marshal(decision.Profile)
		if err != nil {
			return Decision{}, fmt.Errorf("encode profile: %w", err)
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO profiles (profile_id, profile_json) VALUES (?, ?)
			ON CONFLICT(profile_id) DO UPDATE SET profile_json = excluded.profile_json`, cmd.ProfileID, string(profileJSON))
		if err != nil {
			return Decision{}, fmt.Errorf("write profile: %w", err)
		}
		_, err = conn.ExecContext(ctx, "INSERT INTO runtime_jobs (operation_id, profile_json, status) VALUES (?, ?, ?)", operationID, string(profileJSON), JobPending)
		if err != nil {
			return Decision{}, fmt.Errorf("write runtime job: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, "UPDATE operations SET status = ? WHERE operation_id = ?", operationStatus, operationID); err != nil {
		return Decision{}, fmt.Errorf("update operation: %w", err)
	}
	if err := transition(ctx, conn, operationID, "decision", operationStatus); err != nil {
		return Decision{}, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Decision{}, fmt.Errorf("commit owner decision: %w", err)
	}
	return decision, nil
}

func (s *Store) RuntimeJob(ctx context.Context, operationID string) (Job, error) {
	var encoded string
	var job Job
	err := s.db.QueryRowContext(ctx, "SELECT profile_json, status FROM runtime_jobs WHERE operation_id = ?", operationID).Scan(&encoded, &job.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("read runtime job: %w", err)
	}
	if err := json.Unmarshal([]byte(encoded), &job.Profile); err != nil {
		return Job{}, fmt.Errorf("decode runtime job: %w", err)
	}
	return job, nil
}

// ConfirmRuntime atomically records an exact observation and the operation result.
func (s *Store) ConfirmRuntime(ctx context.Context, operationID string, observed profiles.Profile) error {
	return s.confirm(ctx, operationID, observed, "runtime", Applied)
}
func (s *Store) ConfirmRecovered(ctx context.Context, operationID string, observed profiles.Profile) error {
	return s.confirm(ctx, operationID, observed, "recovery", Applied)
}
func (s *Store) FailRuntime(ctx context.Context, id string, p profiles.Profile) error {
	return s.confirm(ctx, id, p, "runtime", Failed)
}
func (s *Store) confirm(ctx context.Context, operationID string, observed profiles.Profile, stage string, outcome Status) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin confirmation: %w", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var encoded string
	var status runtime.JobStatus
	err = conn.QueryRowContext(ctx, "SELECT profile_json, status FROM runtime_jobs WHERE operation_id = ?", operationID).Scan(&encoded, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read runtime job: %w", err)
	}
	var expected profiles.Profile
	if err := json.Unmarshal([]byte(encoded), &expected); err != nil {
		return fmt.Errorf("decode runtime job: %w", err)
	}
	if expected != observed {
		return runtime.ErrObservationMismatch
	}
	if status == runtime.JobStatus(outcome) {
		return nil
	}
	if status != runtime.JobPending {
		return fmt.Errorf("unknown runtime job status %q", status)
	}
	ids := []string{operationID}
	// Later generations cannot be applied without the missing predecessor.
	if outcome == Failed {
		rows, e := conn.QueryContext(ctx, `SELECT operation_id FROM runtime_jobs WHERE status='Pending' AND json_extract(profile_json,'$.ID')=? AND rowid>(SELECT rowid FROM runtime_jobs WHERE operation_id=?) ORDER BY rowid`, expected.ID, operationID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if e := rows.Scan(&id); e != nil {
				return e
			}
			ids = append(ids, id)
		}
		if e := rows.Err(); e != nil {
			return e
		}
	}
	for _, operationID := range ids {
		if _, err := conn.ExecContext(ctx, "UPDATE runtime_jobs SET status = ? WHERE operation_id = ?", outcome, operationID); err != nil {
			return fmt.Errorf("update runtime job: %w", err)
		}
		if _, err := conn.ExecContext(ctx, "UPDATE operations SET status = ? WHERE operation_id = ?", outcome, operationID); err != nil {
			return fmt.Errorf("update operation: %w", err)
		}
		if err := transition(ctx, conn, operationID, stage, outcome); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit runtime confirmation: %w", err)
	}
	return nil
}

// PendingRuntimeJobs returns the oldest pending job for each profile, in
// insertion order. Later generations wait for earlier pending work.
func (s *Store) PendingRuntimeJobs(ctx context.Context, after int64, limit int) ([]runtime.PendingJob, error) {
	if after < 0 || limit < 1 || limit > 1000 {
		return nil, errors.New("invalid pending job page")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT job.rowid, job.operation_id
		FROM runtime_jobs AS job
		WHERE job.status = ? AND job.rowid > ? AND NOT EXISTS (
			SELECT 1 FROM runtime_jobs AS earlier
			WHERE earlier.status = ? AND earlier.rowid < job.rowid
			AND json_extract(earlier.profile_json, '$.ID') = json_extract(job.profile_json, '$.ID')
		)
		ORDER BY job.rowid LIMIT ?`, runtime.JobPending, after, runtime.JobPending, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending jobs: %w", err)
	}
	defer rows.Close()
	var jobs []runtime.PendingJob
	for rows.Next() {
		var job runtime.PendingJob
		if err := rows.Scan(&job.Cursor, &job.OperationID); err != nil {
			return nil, fmt.Errorf("scan pending job: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending jobs: %w", err)
	}
	return jobs, nil
}
