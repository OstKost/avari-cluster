package runtime

import (
	"context"
	"errors"
	"fmt"
)

// PendingJob identifies a persisted job and its position in a scan.
type PendingJob struct {
	OperationID string
	Cursor      int64
}

type PendingStore interface {
	PendingRuntimeJobs(context.Context, int64, int) ([]PendingJob, error)
}

type Worker struct {
	Store      PendingStore
	Reconciler *Reconciler
}

// RunBatch visits one page of pending jobs. It continues after individual
// failures so another profile can make progress. Pass the returned cursor to
// the next call; zero indicates the scan is complete. Start a new scan at zero
// to retry failures and discover versions unblocked by the previous scan.
func (w *Worker) RunBatch(ctx context.Context, cursor int64, limit int) (int64, error) {
	jobs, err := w.Store.PendingRuntimeJobs(ctx, cursor, limit)
	if err != nil {
		return 0, fmt.Errorf("list pending jobs: %w", err)
	}
	if len(jobs) == 0 {
		return 0, nil
	}
	var failures []error
	var next int64
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return next, errors.Join(append(failures, err)...)
		}
		next = job.Cursor
		if err := w.Reconciler.Reconcile(ctx, job.OperationID); err != nil {
			failures = append(failures, fmt.Errorf("operation %q: %w", job.OperationID, err))
		}
	}
	return next, errors.Join(failures...)
}
