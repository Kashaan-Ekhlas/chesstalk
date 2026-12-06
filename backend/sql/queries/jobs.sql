-- name: EnqueueJob :one
-- The partial unique index makes active jobs idempotent. DO UPDATE (rather
-- than DO NOTHING plus a second SELECT) returns the winner atomically even when
-- concurrent transactions insert the same dedupe key.
INSERT INTO jobs (kind, payload, dedupe_key, max_attempts, run_after)
VALUES (@kind, @payload, @dedupe_key, @max_attempts, now())
ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL AND status IN ('queued', 'running')
DO UPDATE SET updated_at = jobs.updated_at
RETURNING *;

-- name: ClaimJob :one
WITH next AS (
    SELECT id FROM jobs
    WHERE status = 'queued' AND run_after <= now()
    ORDER BY run_after, id
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
UPDATE jobs AS j
SET status = 'running',
    attempts = attempts + 1,
    locked_by = @worker_id,
    locked_at = now(),
    updated_at = now()
FROM next
WHERE j.id = next.id
RETURNING j.*;

-- name: HeartbeatJob :execrows
UPDATE jobs
SET locked_at = now(), updated_at = now()
WHERE id = @id AND status = 'running' AND locked_by = @worker_id;

-- name: UpdateJobProgress :exec
UPDATE jobs
SET progress = @progress, updated_at = now()
WHERE id = @id AND status = 'running' AND locked_by = @worker_id;

-- name: CompleteJob :execrows
UPDATE jobs
SET status = 'succeeded', progress = @progress, result = @result,
    locked_by = NULL, locked_at = NULL, updated_at = now()
WHERE id = @id AND status = 'running' AND locked_by = @worker_id;

-- name: RetryJob :execrows
UPDATE jobs
SET status = 'queued', locked_by = NULL, locked_at = NULL,
    last_error = @last_error, run_after = @run_after, updated_at = now()
WHERE id = @id AND status = 'running' AND locked_by = @worker_id;

-- name: FailJob :execrows
UPDATE jobs
SET status = 'failed', last_error = @last_error, locked_by = NULL,
    locked_at = NULL, updated_at = now()
WHERE id = @id AND status = 'running' AND locked_by = @worker_id;

-- name: RequeueStaleJobs :many
UPDATE jobs
SET status = 'queued', locked_by = NULL, locked_at = NULL,
    last_error = 'visibility timeout: worker did not heartbeat',
    run_after = now(), updated_at = now()
WHERE status = 'running'
  AND locked_at < now() - make_interval(secs => @timeout_seconds::double precision)
RETURNING *;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = @id;

-- name: GetActiveJobByDedupe :one
SELECT * FROM jobs
WHERE dedupe_key = @dedupe_key AND status IN ('queued', 'running')
LIMIT 1;
