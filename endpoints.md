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
| `POST` | `/api/v1/players/{username}/analyze?time_class={class}` | Returns the current analysis (`200`) or enqueues an analysis job (`202`). The job is deduplicated per player and per requested time class. An explicit class the player has never played returns `422 no_games_in_time_class`. Strict rate limit; fails closed if the limiter is unavailable. |
| `POST` | `/api/v1/players/{username}/refresh?time_class={class}` | Cheaply re-checks Chess.com for new games. Returns `200 {"status":"up_to_date"}` when nothing changed or `202` with a job when it did. Enforces a per-player, per-class cooldown (`429` with `can_refresh_at`). |
| `GET` | `/api/v1/players/{username}/analysis?time_class={class}` | Returns the newest published analysis for a player (optionally pinned to one class). Includes response-only freshness fields `stale` and `can_refresh_at`. Returns `404` until a card exists. Old rows with a null scouting report are filled with the deterministic summary on read. |
| `POST` | `/api/v1/players/{username}/chat?time_class={class}` | Streams a scoped coach answer over SSE. Body: `{"messages":[{"role":"user","content":"..."}]}` with at most 12 recent turns. Returns `409` until the player is analysed, `503` when no LLM is configured, and `429` on the chat rate limit or daily cap. Strict rate limit; fails closed without Redis. |

`username` is the public Chess.com username: 2-25 letters, digits, `_` or `-`, case-insensitive.
`time_class` is optional on all player routes: `bullet`, `blitz`, `rapid` or `daily`. Omit it to
read the newest card regardless of class; the worker then auto-selects the configured default or
the busiest class.

The scouting report's opening sentence is generated deterministically in Go from the analysed
sample and confidence. Its `summary`, `playstyle`, `strengths`, `weaknesses` and `training_tips`
fields are unchanged. Each `metric_keys` entry points at an entry in `metrics`, where `n` carries
the sample size used by the engine; the UI does not repeat `n` beside the prose evidence.

### Coach SSE events

The response is `text/event-stream` with a short comment first, then:

```
event: delta
data: {"text":"..."}

event: done
data: {"done":true}
```

Mid-stream failures send `event: error` with `{"code","message"}` followed by `done`. The server
trims history, caps each message at 2000 characters and 16 KB of input, and keeps player data in
a labelled untrusted JSON block. Heartbeat comments are sent every 15 seconds.

## Compare

| Method | Path | Description |
|---|---|---|
| `GET` | `/api/v1/compare?a={username}&b={username}&time_class={class}` | Returns both current analyses as `{"a": {...}, "b": {...}}` with freshness fields. `time_class` is optional and applies to both sides. Returns `409` with `details.missing` (`["a"]`/`["b"]`) when a side has not been analysed. |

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
| `422` | Feedback validation failed, or the LLM blocked the coach answer. |
| `429` | Per-IP/per-player limit, chat daily cap, or refresh cooldown; see `Retry-After`. |
| `502` | The LLM provider failed before streaming started. |
| `503` | Redis limiter unavailable on strict routes, no LLM configured for chat, or Chess.com is rate limiting the API. |
