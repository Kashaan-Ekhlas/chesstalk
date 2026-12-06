package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// JobStore is the queue persistence subset the worker needs. store.Store
// satisfies it; tests use a fake.
type JobStore interface {
	ClaimJob(ctx context.Context, workerID string) (store.Job, bool, error)
	Heartbeat(ctx context.Context, id int64, workerID string) (bool, error)
	UpdateProgress(ctx context.Context, id int64, workerID string, progress json.RawMessage) error
	CompleteJob(ctx context.Context, id int64, workerID string, progress, result json.RawMessage) error
	RetryJob(ctx context.Context, id int64, workerID, lastError string, runAfter time.Time) error
	FailJob(ctx context.Context, id int64, workerID, lastError string) error
	RequeueStaleJobs(ctx context.Context, timeout time.Duration) ([]store.Job, error)
}

// Handler executes one job kind. progress is serialised and safe to call from
// any goroutine; result is stored verbatim on success.
type Handler func(ctx context.Context, job store.Job, progress ProgressFunc) (json.RawMessage, error)

// Worker polls the Postgres queue and executes registered job handlers.
type Worker struct {
	cfg      config.Config
	store    JobStore
	handlers map[string]Handler
	log      *slog.Logger
	id       string
	now      func() time.Time
	sleep    func(ctx context.Context, d time.Duration) error
	rand     func() float64
}

// NewWorker constructs a worker with one handler per job kind.
func NewWorker(cfg config.Config, st JobStore, handlers map[string]Handler, log *slog.Logger) *Worker {
	if log == nil {
		log = slog.Default()
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	return &Worker{
		cfg: cfg, store: st, handlers: handlers, log: log,
		id:    fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano()),
		now:   time.Now,
		sleep: sleepContext,
		rand:  rand.Float64,
	}
}

// ID returns this worker's queue identity.
func (w *Worker) ID() string { return w.id }

// Run processes jobs until ctx is cancelled. It starts WorkerConcurrency
// consumers and one reaper for timed-out jobs.
func (w *Worker) Run(ctx context.Context) error {
	concurrency := w.cfg.WorkerConcurrency
	if concurrency < 1 {
		concurrency = 1
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.reapLoop(ctx)
	}()

	errCh := make(chan error, concurrency)
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := w.consume(ctx)
			if !errors.Is(err, context.Canceled) {
				select {
				case errCh <- err:
				default:
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case err := <-errCh:
		return err
	case <-done:
		return nil
	case <-ctx.Done():
		<-done
		return nil
	}
}

func (w *Worker) consume(ctx context.Context) error {
	poll := w.cfg.JobPollInterval
	if poll <= 0 {
		poll = time.Second
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		job, ok, err := w.store.ClaimJob(ctx, w.id)
		if err != nil {
			w.log.ErrorContext(ctx, "claim job", slog.Any("error", err))
			if err := w.sleep(ctx, poll); err != nil {
				return err
			}
			continue
		}
		if !ok {
			if err := w.sleep(ctx, poll); err != nil {
				return err
			}
			continue
		}
		w.runJob(ctx, job)
	}
}

func (w *Worker) reapLoop(ctx context.Context) {
	interval := w.cfg.JobVisibilityTimeout
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	interval /= 3
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reclaimed, err := w.store.RequeueStaleJobs(ctx, w.cfg.JobVisibilityTimeout)
			if err != nil {
				w.log.WarnContext(ctx, "requeue stale jobs", slog.Any("error", err))
				continue
			}
			for i := range reclaimed {
				w.log.WarnContext(ctx, "reclaimed stale job",
					slog.Int64("job_id", reclaimed[i].ID), slog.Int("attempts", reclaimed[i].Attempts))
			}
		}
	}
}

func (w *Worker) runJob(parent context.Context, job store.Job) {
	handler, ok := w.handlers[job.Kind]
	if !ok {
		w.finishFailure(parent, job, fmt.Sprintf("no handler for job kind %q", job.Kind))
		return
	}

	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	hb := newHeartbeat(w.store, job.ID, w.id, w.cfg.JobVisibilityTimeout, w.now, w.log)
	hb.cancel = cancel
	go hb.loop(ctx)

	report := func(update Progress) {
		data, err := json.Marshal(update)
		if err != nil {
			w.log.WarnContext(ctx, "marshal progress", slog.Any("error", err))
			return
		}
		hb.report(data)
	}

	w.log.InfoContext(parent, "job started",
		slog.Int64("job_id", job.ID), slog.String("kind", job.Kind), slog.Int("attempt", job.Attempts))
	result, err := handler(ctx, job, report)
	progress, owned := hb.stop()

	if !owned {
		w.log.WarnContext(parent, "job lease lost; leaving it to the reaper",
			slog.Int64("job_id", job.ID), slog.String("kind", job.Kind))
		return
	}
	if err != nil {
		if ctx.Err() != nil && parent.Err() != nil {
			// Shutting down: release the lease immediately so another worker can
			// pick the job up without waiting for the visibility timeout.
			w.releaseOnShutdown(parent, job, err, progress)
			return
		}
		w.finishFailure(parent, job, err.Error())
		return
	}
	if len(result) == 0 {
		result = json.RawMessage(`{}`)
	}
	if err := w.store.CompleteJob(parent, job.ID, w.id, progress, result); err != nil {
		w.log.ErrorContext(parent, "complete job", slog.Int64("job_id", job.ID), slog.Any("error", err))
		return
	}
	w.log.InfoContext(parent, "job succeeded", slog.Int64("job_id", job.ID), slog.String("kind", job.Kind))
}

func (w *Worker) releaseOnShutdown(parent context.Context, job store.Job, cause error, progress json.RawMessage) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := w.store.RetryJob(ctx, job.ID, w.id, "worker shutdown: "+cause.Error(), w.now()); err != nil {
		w.log.WarnContext(ctx, "release job on shutdown", slog.Int64("job_id", job.ID), slog.Any("error", err))
	}
}

func (w *Worker) finishFailure(ctx context.Context, job store.Job, message string) {
	if job.Attempts >= job.MaxAttempts {
		if err := w.store.FailJob(ctx, job.ID, w.id, message); err != nil {
			w.log.ErrorContext(ctx, "fail job", slog.Int64("job_id", job.ID), slog.Any("error", err))
			return
		}
		w.log.WarnContext(ctx, "job failed permanently",
			slog.Int64("job_id", job.ID), slog.Int("attempts", job.Attempts), slog.String("error", message))
		return
	}
	delay := Backoff(job.Attempts, w.rand())
	runAfter := w.now().Add(delay)
	if err := w.store.RetryJob(ctx, job.ID, w.id, message, runAfter); err != nil {
		w.log.ErrorContext(ctx, "retry job", slog.Int64("job_id", job.ID), slog.Any("error", err))
		return
	}
	w.log.WarnContext(ctx, "job scheduled for retry",
		slog.Int64("job_id", job.ID), slog.Int("attempts", job.Attempts), slog.Duration("delay", delay))
}

// Backoff returns the retry delay after a failed attempt. It grows
// exponentially and adds up to 20% jitter (rnd in [0,1)).
func Backoff(attempt int, rnd float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := 2 * time.Second
	exponent := math.Min(float64(attempt-1), 8)
	delay := time.Duration(float64(base) * math.Pow(2, exponent))
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	if rnd < 0 {
		rnd = 0
	}
	if rnd >= 1 {
		rnd = 0.999
	}
	return delay + time.Duration(float64(delay)*0.2*rnd)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// heartbeat owns the job lease and throttled progress writes.
type heartbeat struct {
	store    JobStore
	jobID    int64
	workerID string
	interval time.Duration
	now      func() time.Time
	log      *slog.Logger
	cancel   context.CancelFunc

	mu      sync.Mutex
	latest  json.RawMessage
	dirty   bool
	owned   bool
	stopped bool
}

func newHeartbeat(st JobStore, jobID int64, workerID string, visibility time.Duration, now func() time.Time, log *slog.Logger) *heartbeat {
	interval := visibility / 3
	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}
	if interval > 2*time.Second {
		// Progress should be visible to the UI within its 1-2 s polling period,
		// so the heartbeat doubles as a throttled progress flush.
		interval = 2 * time.Second
	}
	return &heartbeat{
		store: st, jobID: jobID, workerID: workerID, interval: interval,
		now: now, log: log, owned: true,
	}
}

func (h *heartbeat) report(progress json.RawMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return
	}
	h.latest = progress
	h.dirty = true
}

func (h *heartbeat) loop(ctx context.Context) {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !h.tick(ctx) {
				return
			}
		}
	}
}

func (h *heartbeat) tick(ctx context.Context) bool {
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return false
	}
	progress := h.latest
	dirty := h.dirty
	h.dirty = false
	h.mu.Unlock()

	owned, err := h.store.Heartbeat(ctx, h.jobID, h.workerID)
	if err != nil {
		h.log.WarnContext(ctx, "job heartbeat", slog.Int64("job_id", h.jobID), slog.Any("error", err))
		return true
	}
	if !owned {
		h.mu.Lock()
		h.owned = false
		cancel := h.cancel
		h.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return false
	}
	if dirty && len(progress) > 0 {
		if err := h.store.UpdateProgress(ctx, h.jobID, h.workerID, progress); err != nil {
			h.log.WarnContext(ctx, "update job progress", slog.Int64("job_id", h.jobID), slog.Any("error", err))
		}
	}
	return true
}

// stop ends heartbeating, flushes the latest progress and reports whether the
// lease was still owned.
func (h *heartbeat) stop() (json.RawMessage, bool) {
	h.mu.Lock()
	h.stopped = true
	progress := h.latest
	owned := h.owned
	h.mu.Unlock()
	return progress, owned
}
