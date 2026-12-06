package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

type fakeJobStore struct {
	mu             sync.Mutex
	jobs           map[int64]*store.Job
	nextID         int64
	events         chan int64
	completeCalls  int
	failCalls      int
	retryCalls     []time.Time
	progress       map[int64]json.RawMessage
	heartbeatOK    bool
	heartbeats     int
	ignoreRunAfter bool
}

func newFakeJobStore() *fakeJobStore {
	return &fakeJobStore{
		jobs:        make(map[int64]*store.Job),
		events:      make(chan int64, 16),
		progress:    make(map[int64]json.RawMessage),
		heartbeatOK: true,
	}
}

func (f *fakeJobStore) enqueue(kind string, payload json.RawMessage, maxAttempts int) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	job := &store.Job{
		ID: f.nextID, Kind: kind, Payload: payload, Status: store.JobQueued,
		MaxAttempts: maxAttempts, RunAfter: time.Now().Add(-time.Second),
	}
	f.jobs[job.ID] = job
	return job.ID
}

func (f *fakeJobStore) ClaimJob(_ context.Context, workerID string) (store.Job, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id := f.nextID; id >= 1; id-- {
		job := f.jobs[id]
		if job.Status != store.JobQueued {
			continue
		}
		if !f.ignoreRunAfter && job.RunAfter.After(time.Now()) {
			continue
		}
		job.Status = store.JobRunning
		job.Attempts++
		job.LockedBy = &workerID
		now := time.Now()
		job.LockedAt = &now
		return *job, true, nil
	}
	return store.Job{}, false, nil
}

func (f *fakeJobStore) Heartbeat(_ context.Context, id int64, workerID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heartbeats++
	job := f.jobs[id]
	return f.heartbeatOK && job != nil && job.Status == store.JobRunning && job.LockedBy != nil && *job.LockedBy == workerID, nil
}

func (f *fakeJobStore) UpdateProgress(_ context.Context, id int64, _ string, progress json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.progress[id] = append(json.RawMessage(nil), progress...)
	return nil
}

func (f *fakeJobStore) CompleteJob(_ context.Context, id int64, _ string, progress, result json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completeCalls++
	job := f.jobs[id]
	job.Status = store.JobSucceeded
	job.Progress = append(json.RawMessage(nil), progress...)
	job.Result = append(json.RawMessage(nil), result...)
	f.events <- id
	return nil
}

func (f *fakeJobStore) RetryJob(_ context.Context, id int64, _, lastError string, runAfter time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retryCalls = append(f.retryCalls, runAfter)
	job := f.jobs[id]
	job.Status = store.JobQueued
	job.LastError = &lastError
	job.RunAfter = runAfter
	f.events <- id
	return nil
}

func (f *fakeJobStore) FailJob(_ context.Context, id int64, _, lastError string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failCalls++
	job := f.jobs[id]
	job.Status = store.JobFailed
	job.LastError = &lastError
	f.events <- id
	return nil
}

func (f *fakeJobStore) RequeueStaleJobs(context.Context, time.Duration) ([]store.Job, error) {
	return nil, nil
}

func testWorkerConfig() config.Config {
	return config.Config{
		WorkerConcurrency:    1,
		JobPollInterval:      time.Millisecond,
		JobVisibilityTimeout: 50 * time.Millisecond,
	}
}

func startWorker(t *testing.T, st JobStore, handlers map[string]Handler) (*Worker, context.CancelFunc, <-chan error) {
	t.Helper()
	w := NewWorker(testWorkerConfig(), st, handlers, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	return w, cancel, done
}

func waitEvent(t *testing.T, events <-chan int64) int64 {
	t.Helper()
	select {
	case id := <-events:
		return id
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for worker")
		return 0
	}
}

func TestWorkerCompletesJob(t *testing.T) {
	st := newFakeJobStore()
	id := st.enqueue("test", json.RawMessage(`{"n":1}`), 3)
	var progressCalls int
	handler := func(_ context.Context, job store.Job, progress ProgressFunc) (json.RawMessage, error) {
		if job.ID != id {
			t.Errorf("job id = %d", job.ID)
		}
		progress(Progress{Phase: "working", GamesTotal: 2, GamesProcessed: 1})
		progressCalls++
		return json.RawMessage(`{"ok":true}`), nil
	}
	_, cancel, done := startWorker(t, st, map[string]Handler{"test": handler})
	waitEvent(t, st.events)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	job := st.jobs[id]
	if job.Status != store.JobSucceeded || string(job.Result) != `{"ok":true}` {
		t.Errorf("job = %+v", job)
	}
	var progress Progress
	if err := json.Unmarshal(job.Progress, &progress); err != nil {
		t.Fatalf("progress = %s", job.Progress)
	}
	if progress.Phase != "working" || progress.GamesProcessed != 1 {
		t.Errorf("progress = %+v", progress)
	}
	if progressCalls != 1 {
		t.Errorf("handler progress calls = %d", progressCalls)
	}
}

func TestWorkerRetriesThenSucceeds(t *testing.T) {
	st := newFakeJobStore()
	st.ignoreRunAfter = true
	id := st.enqueue("test", json.RawMessage(`{}`), 3)
	var attempts int
	var mu sync.Mutex
	handler := func(context.Context, store.Job, ProgressFunc) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts == 1 {
			return nil, errors.New("transient")
		}
		return json.RawMessage(`{}`), nil
	}
	_, cancel, done := startWorker(t, st, map[string]Handler{"test": handler})
	waitEvent(t, st.events) // retry
	before := time.Now()
	waitEvent(t, st.events) // success
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.jobs[id].Status != store.JobSucceeded {
		t.Errorf("status = %q", st.jobs[id].Status)
	}
	if len(st.retryCalls) != 1 {
		t.Fatalf("retries = %d", len(st.retryCalls))
	}
	if st.retryCalls[0].Before(before) {
		t.Errorf("retry run_after = %v, want future", st.retryCalls[0])
	}
	if st.jobs[id].Attempts != 2 {
		t.Errorf("attempts = %d", st.jobs[id].Attempts)
	}
}

func TestWorkerTerminalFailure(t *testing.T) {
	st := newFakeJobStore()
	id := st.enqueue("test", json.RawMessage(`{}`), 1)
	_, cancel, done := startWorker(t, st, map[string]Handler{
		"test": func(context.Context, store.Job, ProgressFunc) (json.RawMessage, error) {
			return nil, errors.New("permanent")
		},
	})
	waitEvent(t, st.events)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	job := st.jobs[id]
	if job.Status != store.JobFailed || job.LastError == nil || *job.LastError != "permanent" {
		t.Errorf("job = %+v", job)
	}
}

func TestWorkerUnknownKindFails(t *testing.T) {
	st := newFakeJobStore()
	id := st.enqueue("mystery", json.RawMessage(`{}`), 1)
	_, cancel, done := startWorker(t, st, nil)
	waitEvent(t, st.events)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.jobs[id].Status != store.JobFailed {
		t.Errorf("status = %q", st.jobs[id].Status)
	}
}

func TestHeartbeatReportsProgressAndOwnershipLoss(t *testing.T) {
	st := newFakeJobStore()
	id := st.enqueue("test", json.RawMessage(`{}`), 1)
	// Move the job to running so heartbeat owns it.
	_, ok, err := st.ClaimJob(context.Background(), "worker")
	if err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	hb := newHeartbeat(st, id, "worker", 30*time.Millisecond, time.Now, slog.New(slog.DiscardHandler))
	canceled := false
	hb.cancel = func() { canceled = true }
	hb.report(json.RawMessage(`{"phase":"working"}`))
	if !hb.tick(context.Background()) {
		t.Fatal("tick reported lost ownership while still owned")
	}
	st.mu.Lock()
	if string(st.progress[id]) != `{"phase":"working"}` {
		t.Errorf("progress = %s", st.progress[id])
	}
	st.mu.Unlock()

	st.mu.Lock()
	st.heartbeatOK = false
	st.mu.Unlock()
	if hb.tick(context.Background()) {
		t.Fatal("tick did not report lost ownership")
	}
	if !canceled {
		t.Error("lost ownership did not cancel the job context")
	}
	_, owned := hb.stop()
	if owned {
		t.Error("stop reported an owned lease after loss")
	}
}

func TestNewAnalyzeHandlerRejectsBadPayload(t *testing.T) {
	handler := NewAnalyzeHandler(nil)
	_, err := handler(context.Background(), store.Job{Payload: json.RawMessage(`not json`)}, ignoreProgress)
	if err == nil {
		t.Fatal("invalid payload accepted")
	}
}
