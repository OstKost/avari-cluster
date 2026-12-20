// Package runtime reconciles owner decisions with a local VPN runtime.
package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

var ErrObservationMismatch = errors.New("runtime observation does not match desired profile")

type JobStatus string

const (
	JobFailed  JobStatus = "Failed"
	JobPending JobStatus = "Pending"
	JobApplied JobStatus = "Applied"
)

type Job struct {
	Profile profiles.Profile
	Status  JobStatus
}

// Gate implementations must persist operation IDs, make Ensure idempotent and
// fence older generations even when a request is delayed or retried. Observe
// returns nil for a missing profile and no secret material.
type Gate interface {
	Ensure(context.Context, string, profiles.Profile) error
	Observe(context.Context, string) (*profiles.Profile, error)
}

type Store interface {
	RuntimeJob(context.Context, string) (Job, error)
	FailRuntime(context.Context, string, profiles.Profile) error
	ConfirmRuntime(context.Context, string, profiles.Profile) error
	ConfirmRecovered(context.Context, string, profiles.Profile) error
}

type ExecutionGuard interface {
	AuthorizeExecution(context.Context, string) error
}

type Reconciler struct {
	Store Store
	Gate  Gate
	Guard ExecutionGuard
}

// Reconcile confirms success only when the runtime independently reports the
// exact generation and desired state. An uncertain result remains retryable.
func (r *Reconciler) Reconcile(ctx context.Context, operationID string) error {
	job, err := r.Store.RuntimeJob(ctx, operationID)
	if err != nil {
		return fmt.Errorf("load runtime job: %w", err)
	}
	if job.Status == JobApplied || job.Status == JobFailed {
		return nil
	}
	if job.Status != JobPending {
		return fmt.Errorf("unknown runtime job status %q", job.Status)
	}
	if r.Guard == nil {
		return errors.New("runtime execution guard is required")
	}
	if err := r.Guard.AuthorizeExecution(ctx, operationID); err != nil {
		return fmt.Errorf("authorize runtime execution: %w", err)
	}
	actual, err := r.Gate.Observe(ctx, job.Profile.ID)
	if err != nil {
		return fmt.Errorf("observe runtime: %w", err)
	}
	if actual != nil && *actual == job.Profile {
		return r.Store.ConfirmRecovered(ctx, operationID, *actual)
	}
	if actual != nil && (actual.Version >= job.Profile.Version || actual.OwnerID != job.Profile.OwnerID || actual.ID != job.Profile.ID || actual.Protocol != job.Profile.Protocol) {
		return ErrObservationMismatch
	}
	if err := r.Guard.AuthorizeExecution(ctx, operationID); err != nil {
		return fmt.Errorf("reauthorize runtime mutation: %w", err)
	}
	if err := r.Gate.Ensure(ctx, operationID, job.Profile); err != nil {
		if errors.Is(err, profiles.ErrOperationIDReuse) {
			return r.Store.FailRuntime(ctx, operationID, job.Profile)
		}
		return fmt.Errorf("ensure runtime: %w", err)
	}
	actual, err = r.Gate.Observe(ctx, job.Profile.ID)
	if err != nil {
		return fmt.Errorf("observe runtime after ensure: %w", err)
	}
	if actual == nil || *actual != job.Profile {
		return ErrObservationMismatch
	}
	return r.Store.ConfirmRuntime(ctx, operationID, *actual)
}
