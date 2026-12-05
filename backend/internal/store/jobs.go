package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// Job statuses.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// Job is a queued unit of asynchronous work.
type Job struct {
	ID          int64
	Kind        string
	Payload     json.RawMessage
	DedupeKey   *string
	Status      string
	Attempts    int
	MaxAttempts int
	RunAfter    time.Time
	LockedBy    *string
	LockedAt    *time.Time
	Progress    json.RawMessage
	Result      json.RawMessage
	LastError   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// EnqueueInput describes a new job.
type EnqueueInput struct {
	Kind        string
	Payload     json.RawMessage
	DedupeKey   *string
	MaxAttempts int
}

// EnqueueJob inserts a job, or returns the existing queued/running job with
// the same dedupe key. This makes POST /analyze idempotent. Under Read
// Committed, a concurrent insert can make DO NOTHING skip while the fallback
// SELECT cannot yet see the other row; a bounded fresh lookup closes that race.
func (s *Store) EnqueueJob(ctx context.Context, in EnqueueInput) (Job, error) {
	maxAttempts := in.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 3
	}
	if len(in.Payload) == 0 {
		in.Payload = json.RawMessage(`{}`)
	}
	row, err := s.q.EnqueueJob(ctx, db.EnqueueJobParams{
		Kind:        in.Kind,
		Payload:     in.Payload,
		DedupeKey:   in.DedupeKey,
		MaxAttempts: safeInt32(maxAttempts),
	})
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) && in.DedupeKey != nil {
			for range 3 {
				existing, ok, lookupErr := s.ActiveJobByDedupe(ctx, *in.DedupeKey)
				if lookupErr != nil {
					return Job{}, lookupErr
				}
				if ok {
					return existing, nil
				}
			}
		}
		return Job{}, fmt.Errorf("enqueue job: %w", err)
	}
	return toJob(db.Job(row)), nil
}

// ClaimJob atomically claims one runnable job. The bool is false when the
// queue is empty.
func (s *Store) ClaimJob(ctx context.Context, workerID string) (Job, bool, error) {
	row, err := s.q.ClaimJob(ctx, &workerID)
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return Job{}, false, nil
		}
		return Job{}, false, fmt.Errorf("claim job: %w", err)
	}
	return toJob(row), true, nil
}

// Heartbeat extends a running job's visibility lease. It reports whether the
// lease is still owned.
func (s *Store) Heartbeat(ctx context.Context, id int64, workerID string) (bool, error) {
	n, err := s.q.HeartbeatJob(ctx, db.HeartbeatJobParams{ID: id, WorkerID: &workerID})
	if err != nil {
		return false, fmt.Errorf("heartbeat job %d: %w", id, err)
	}
	return n > 0, nil
}

// UpdateProgress replaces a job's progress document.
func (s *Store) UpdateProgress(ctx context.Context, id int64, workerID string, progress json.RawMessage) error {
	if len(progress) == 0 {
		progress = json.RawMessage(`{}`)
	}
	err := s.q.UpdateJobProgress(ctx, db.UpdateJobProgressParams{
		ID: id, WorkerID: &workerID, Progress: progress,
	})
	if err != nil {
		return fmt.Errorf("update job progress %d: %w", id, err)
	}
	return nil
}

// CompleteJob marks a job succeeded with a final result document.
func (s *Store) CompleteJob(ctx context.Context, id int64, workerID string, progress, result json.RawMessage) error {
	if len(progress) == 0 {
		progress = json.RawMessage(`{}`)
	}
	if len(result) == 0 {
		result = json.RawMessage(`{}`)
	}
	n, err := s.q.CompleteJob(ctx, db.CompleteJobParams{
		ID: id, WorkerID: &workerID, Progress: progress, Result: result,
	})
	if err != nil {
		return fmt.Errorf("complete job %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("complete job %d: %w", id, ErrNotFound)
	}
	return nil
}

// RetryJob puts a job back in the queue after a retryable failure.
func (s *Store) RetryJob(ctx context.Context, id int64, workerID, lastError string, runAfter time.Time) error {
	n, err := s.q.RetryJob(ctx, db.RetryJobParams{
		ID: id, WorkerID: &workerID, LastError: &lastError, RunAfter: runAfter,
	})
	if err != nil {
		return fmt.Errorf("retry job %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("retry job %d: %w", id, ErrNotFound)
	}
	return nil
}

// FailJob terminally fails a job.
func (s *Store) FailJob(ctx context.Context, id int64, workerID, lastError string) error {
	n, err := s.q.FailJob(ctx, db.FailJobParams{ID: id, WorkerID: &workerID, LastError: &lastError})
	if err != nil {
		return fmt.Errorf("fail job %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("fail job %d: %w", id, ErrNotFound)
	}
	return nil
}

// GetJob returns a job by id.
func (s *Store) GetJob(ctx context.Context, id int64) (Job, error) {
	row, err := s.q.GetJob(ctx, id)
	if err != nil {
		return Job{}, fmt.Errorf("get job %d: %w", id, mapErr(err))
	}
	return toJob(row), nil
}

// ActiveJobByDedupe returns the queued/running job for a dedupe key.
func (s *Store) ActiveJobByDedupe(ctx context.Context, key string) (Job, bool, error) {
	row, err := s.q.GetActiveJobByDedupe(ctx, &key)
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return Job{}, false, nil
		}
		return Job{}, false, fmt.Errorf("active job by dedupe: %w", err)
	}
	return toJob(row), true, nil
}

// RequeueStaleJobs reclaims jobs whose worker stopped heartbeating.
func (s *Store) RequeueStaleJobs(ctx context.Context, timeout time.Duration) ([]Job, error) {
	rows, err := s.q.RequeueStaleJobs(ctx, timeout.Seconds())
	if err != nil {
		return nil, fmt.Errorf("requeue stale jobs: %w", err)
	}
	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		out = append(out, toJob(row))
	}
	return out, nil
}

func toJob(j db.Job) Job {
	return Job{
		ID: j.ID, Kind: j.Kind, Payload: json.RawMessage(j.Payload),
		DedupeKey: j.DedupeKey, Status: j.Status, Attempts: int(j.Attempts),
		MaxAttempts: int(j.MaxAttempts), RunAfter: j.RunAfter,
		LockedBy: j.LockedBy, LockedAt: j.LockedAt,
		Progress: json.RawMessage(j.Progress), Result: json.RawMessage(j.Result),
		LastError: j.LastError, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
}
