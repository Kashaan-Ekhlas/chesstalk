//go:build integration

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	st, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func cleanJobs(t *testing.T, st *Store) {
	t.Helper()
	if _, err := st.Pool().Exec(context.Background(), "TRUNCATE jobs RESTART IDENTITY"); err != nil {
		t.Fatalf("truncate jobs: %v", err)
	}
}

func TestJobQueueConcurrentClaim(t *testing.T) {
	st := testStore(t)
	cleanJobs(t, st)
	ctx := context.Background()

	const total = 24
	for i := range total {
		key := "itest-claim-" + time.Now().Format("150405.000000000") + "-" + string(rune('a'+i%26))
		payload := json.RawMessage(`{"n":1}`)
		if _, err := st.EnqueueJob(ctx, EnqueueInput{
			Kind: "itest", Payload: payload, DedupeKey: &key, MaxAttempts: 2,
		}); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}

	var (
		mu      sync.Mutex
		claimed = make(map[int64]int)
	)
	var remaining atomic.Int64
	remaining.Store(total)
	deadline := time.Now().Add(10 * time.Second)

	var wg sync.WaitGroup
	for w := range 8 {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			workerID := fmt.Sprintf("itest-worker-%d", w)
			for remaining.Load() > 0 {
				if time.Now().After(deadline) {
					t.Errorf("timed out with %d jobs unclaimed", remaining.Load())
					return
				}
				job, ok, err := st.ClaimJob(ctx, workerID)
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if !ok {
					// Other claimers may hold the only visible queued row via
					// SKIP LOCKED, so an empty claim is not proof the queue is
					// drained. Retry until the shared counter reaches zero.
					time.Sleep(time.Millisecond)
					continue
				}
				mu.Lock()
				claimed[job.ID]++
				mu.Unlock()
				remaining.Add(-1)
				if err := st.CompleteJob(ctx, job.ID, workerID, json.RawMessage(`{}`), json.RawMessage(`{}`)); err != nil {
					t.Errorf("complete %d: %v", job.ID, err)
				}
			}
		}(w)
	}
	wg.Wait()

	if len(claimed) != total {
		t.Fatalf("claimed %d distinct jobs, want %d", len(claimed), total)
	}
	for id, count := range claimed {
		if count != 1 {
			t.Errorf("job %d claimed %d times", id, count)
		}
	}
}

func TestEnqueueJobDeduplicatesConcurrentRequests(t *testing.T) {
	st := testStore(t)
	cleanJobs(t, st)
	ctx := context.Background()
	key := "itest-dedupe"

	var mu sync.Mutex
	ids := make(map[int64]bool)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, err := st.EnqueueJob(ctx, EnqueueInput{
				Kind: "itest", Payload: json.RawMessage(`{}`), DedupeKey: &key, MaxAttempts: 2,
			})
			if err != nil {
				t.Errorf("enqueue: %v", err)
				return
			}
			mu.Lock()
			ids[job.ID] = true
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(ids) != 1 {
		t.Fatalf("dedupe produced %d jobs, want 1", len(ids))
	}
}

func TestRequeueStaleJobs(t *testing.T) {
	st := testStore(t)
	cleanJobs(t, st)
	ctx := context.Background()
	key := "itest-stale"
	job, err := st.EnqueueJob(ctx, EnqueueInput{
		Kind: "itest", Payload: json.RawMessage(`{}`), DedupeKey: &key, MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, ok, err := st.ClaimJob(ctx, "dead-worker")
	if err != nil || !ok || claimed.ID != job.ID {
		t.Fatalf("claim = %+v, %v, %v", claimed, ok, err)
	}
	if _, err := st.Pool().Exec(ctx, "UPDATE jobs SET locked_at = now() - interval '10 minutes' WHERE id = $1", job.ID); err != nil {
		t.Fatalf("age job: %v", err)
	}
	reclaimed, err := st.RequeueStaleJobs(ctx, time.Minute)
	if err != nil {
		t.Fatalf("requeue stale: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0].ID != job.ID || reclaimed[0].Status != JobQueued {
		t.Fatalf("reclaimed = %+v", reclaimed)
	}
	if reclaimed[0].LastError == nil || *reclaimed[0].LastError == "" {
		t.Error("stale job has no error explanation")
	}
}
