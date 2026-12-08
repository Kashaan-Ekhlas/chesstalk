# Chess Profile Analyzer: API Endpoints

Base URL: `http://localhost:8088` (Compose) or `http://localhost:8080` (local default).
All responses are JSON. Errors use the envelope
`{"error":{"code":"...","message":"...","details":{...}}}`.

## Health

| Method | Path | Description |
|---|---|---|
| `GET` | `/healthz` | Liveness check. Returns `200` while the process is running; does not touch dependencies. |
| `GET` | `/readyz` | Readiness check. Returns `200` when Postgres responds, otherwise `503` with a `checks` map. |
| `GET` | `/api/v1/health` | Versioned alias of the liveness check used by the web client. |

## Players

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/v1/players/{username}/analyze` | Returns the current analysis (`200`) or enqueues an analysis job (`202`). The job is deduplicated per player. Strict rate limit; fails closed if the limiter is unavailable. |
| `POST` | `/api/v1/players/{username}/refresh` | Cheaply re-checks Chess.com for new games. Returns `200 {"status":"up_to_date"}` when nothing changed or `202` with a job when it did. Enforces a per-player cooldown (`429` with `can_refresh_at`). |
| `GET` | `/api/v1/players/{username}/analysis` | Returns the newest published analysis for a player. Includes response-only freshness fields `stale` and `can_refresh_at`. Returns `404` until a card exists. |

`username` is the public Chess.com username: 2-25 letters, digits, `_` or `-`, case-insensitive.

## Compare

| Method | Path | Description |
|---|---|---|
| `GET` | `/api/v1/compare?a={username}&b={username}` | Returns both current analyses as `{"a": {...}, "b": {...}}` with freshness fields. Returns `409` with `details.missing` (`["a"]`/`["b"]`) when a side has not been analysed. |

## Jobs

| Method | Path | Description |
|---|---|---|
| `GET` | `/api/v1/jobs/{id}` | Returns one job's status, attempts, progress document and result. Used by the web client to poll an analysis started by `analyze` or `refresh`. |

Job status values: `queued`, `running`, `succeeded`, `failed`. Jobs are backed by Postgres and
claimed by the worker with `FOR UPDATE SKIP LOCKED`.

## Feedback

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/v1/feedback` | Stores demo feedback. Body: `{"message":"...", "rating":1-5}` (`rating` optional). Returns `201` on success. |

## Common status codes

| Code | Meaning |
|---|---|
| `200` | Analysis, metadata or `up_to_date` response. |
| `201` | Feedback stored. |
| `202` | Background job queued; poll `GET /api/v1/jobs/{id}`. |
| `400` | Invalid username, query parameter or request body. |
| `404` | Unknown player/job, or no published analysis yet. |
| `409` | Compare is missing one side (`analysis_not_found`). |
| `410` | The Chess.com account is closed. |
| `422` | Feedback validation failed. |
| `429` | Per-IP rate limit or per-player refresh cooldown; see `Retry-After`. |
| `503` | Redis limiter unavailable on strict routes, or Chess.com is rate limiting the API. |
