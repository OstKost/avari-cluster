package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

// OwnerResult reads an atomic snapshot of an Owner's decision and local job.
// A replica without the local runtime job cannot export an accepted decision.
func (s *Store) OwnerResult(ctx context.Context, ownerID, operationID string) (profiles.OwnerResult, error) {
	var cmdJSON, decisionJSON string
	var operationStatus Status
	var jobStatus sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT o.command_json, o.status, d.decision_json, j.status
		FROM operations o JOIN decisions d ON d.operation_id = o.operation_id
		LEFT JOIN runtime_jobs j ON j.operation_id = o.operation_id
		WHERE o.operation_id = ?`, operationID).Scan(&cmdJSON, &operationStatus, &decisionJSON, &jobStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return profiles.OwnerResult{}, ErrNotFound
	}
	if err != nil {
		return profiles.OwnerResult{}, fmt.Errorf("read owner result: %w", err)
	}
	var cmd profiles.Command
	if err := json.Unmarshal([]byte(cmdJSON), &cmd); err != nil {
		return profiles.OwnerResult{}, err
	}
	if ownerID == "" || ownerID != cmd.OwnerID {
		return profiles.OwnerResult{}, profiles.ErrNotOwner
	}
	var decision profiles.Decision
	if err := json.Unmarshal([]byte(decisionJSON), &decision); err != nil {
		return profiles.OwnerResult{}, err
	}
	switch {
	case decision.Status == profiles.DecisionRejected && decision.Profile == nil && operationStatus == Rejected && !jobStatus.Valid && decision.RejectionDigest != "":
		return profiles.OwnerResult{Decision: decision}, nil
	case decision.Status == profiles.DecisionConflict && decision.Profile == nil && operationStatus == Conflict && !jobStatus.Valid:
		return profiles.OwnerResult{Decision: decision}, nil
	case decision.Status == profiles.DecisionAccepted && decision.Profile != nil && jobStatus.Valid && operationStatus == Applying && jobStatus.String == "Pending":
		return profiles.OwnerResult{Decision: decision}, nil
	case decision.Status == profiles.DecisionAccepted && decision.Profile != nil && jobStatus.Valid && operationStatus == Failed && jobStatus.String == "Failed":
		return profiles.OwnerResult{Decision: decision, Failed: true}, nil
	case decision.Status == profiles.DecisionAccepted && decision.Profile != nil && jobStatus.Valid && operationStatus == Applied && jobStatus.String == "Applied":
		return profiles.OwnerResult{Decision: decision, Applied: true}, nil
	default:
		return profiles.OwnerResult{}, errors.New("owner decision and runtime state are inconsistent")
	}
}
