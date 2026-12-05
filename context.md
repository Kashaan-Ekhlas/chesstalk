# Chess Profile Analyzer: Project Context

Last updated: 2026-12-05

## Overview

Greenfield build of **Chess Profile Analyzer**, a local-first web app that analyses a public
Chess.com player from the official Published-Data API and renders a collectible player card,
a six-axis radar, deterministic strengths/weaknesses, an archetype, AI insights (with a
deterministic fallback) and a streaming "Ask the Coach" chat.

Current state: Phase 0 complete. The repository scaffold builds and runs: Go API with
stdlib router and middleware, Postgres migrations (goose, embedded), SQLC-generated store,
Redis/Postgres Compose services, API/worker/web containers, CI, lint and Makefile. A minimal
Next.js shell renders at the web port. Phase 1 (PubAPI client) is next.

## Architecture

Planned dependency direction (no cycles):

```
cmd/api ─┐                     cmd/worker ─┐
         v                                 v
     httpapi ──> jobs ──> chesscom, pgn, analysis, store, cache, llm, coach
         │                 │
         └──> store/cache/llm/coach
analysis (pure, stdlib only) <── pgn (types)
```

- `internal/config`: environment-only configuration, validated at startup.
- `internal/httpapi`: stdlib `net/http` router, middleware, thin handlers, JSON envelope.
- `internal/chesscom`: PubAPI client (serial, conditional GET, retries, typed models).
- `internal/pgn`: PGN parsing + SAN replay + clock comments behind a small interface.
- `internal/analysis`: pure facts -> metrics -> scores -> archetype -> insights. No I/O.
- `internal/store` (+ `internal/store/db`): repository layer over SQLC-generated pgx code.
- `internal/cache`: Redis read-through cache, rate limiter, refresh cooldown, singleflight.
- `internal/jobs`: Postgres job queue and worker loop; handlers for analyze/refresh.
- `internal/llm`: `Client` interface, Gemini implementation, fake, prompt + output validation.
- `internal/coach`: chat orchestration and guardrails.
- `web`: Next.js (App Router, TypeScript strict, Tailwind) with hand-rolled SVG radar.

Request flow (analyse):
`POST /api/v1/players/{u}/analyze` -> existing analysis (200) or enqueue job (202)
-> worker claims job (`FOR UPDATE SKIP LOCKED`) -> serial PubAPI fetch -> parse PGN -> upsert
`game_facts` -> pure scoring -> optional insights -> `analyses` row -> Redis cache.
`GET /jobs/{id}` exposes progress; the UI polls.

## Decisions Log

- **2026-12-05 — Monorepo layout `backend/` + `web/`.** Matches prompt layout, keeps Go and
  Next.js dependency trees isolated.
- **2026-12-05 — Go module `github.com/Kashaan-Ekhlas/chesstalk`.** Stable import prefix for
  internal packages; repository has no remote yet.
- **2026-12-05 — Postgres-backed job queue, no broker.** Simplest reliable option for a single
  worker; `FOR UPDATE SKIP LOCKED` gives atomic claims, partial unique index gives idempotent
  POST. RabbitMQ remains an optional Phase 9 transport behind `jobs.Store`.
- **2026-12-05 — Hand-rolled SVG radar instead of Recharts.** Exact design-token control,
  smaller client bundle, and easier keyboard/text-alternative accessibility. Recharts remains
  an allowed fallback if the hand-rolled chart becomes a maintenance burden.
- **2026-12-05 — shadcn/ui conventions, locally owned components.** We copy the shadcn
  primitives we need into `web/components/ui` and re-theme them with the design tokens; no
  default shadcn theme ships.
- **2026-12-05 — Go 1.26 toolchain.** The maintained `corentings/chess/v2` and current pgx/goose
  require Go 1.26; the host has Go 1.22 but `GOTOOLCHAIN=auto` and the Docker builder use 1.26.
- **2026-12-05 — `corentings/chess/v2` for SAN replay (license MIT; evaluated in Phase 2).**
  Maintained fork with legal-move generation needed for material/castling/mate features.
  Wrapped behind `internal/pgn` so it can be replaced. Clock comments are parsed by our own
  tolerant PGN scanner because they are comments, not library state.

## Upstream API Notes

Base: `https://api.chess.com/pub`. Documented endpoints only. All access is serial per
process through a size-1 semaphore.

Behaviours to test/handle (from prompt + observed fixtures):
- `username` in responses may differ in case; usernames are case-insensitive for lookup.
- `country` is a URL; ISO code is the final path segment.
- `title`, `avatar`, `name`, `fide`, `accuracies`, `league`, `rated` are optional/late additions.
- Month archives can contain `daily` games with no `rated` field; clock comments only appear in
  some PGNs (`[%clk h:mm:ss(.d)]`).
- `status` may be `basic`, `premium`, `closed`, `closed:fair_play_violations`. UI shows only a
  neutral "account closed" notice and never speculates about fair play.
- Aborted/double-forfeit games are not exposed. Recent/current months may lag 12–24h.
- `429` must honour `Retry-After`; `404` maps to `ErrPlayerNotFound`; `410` is permanent.
- `301` is followed once and the effective URL recorded.
- Conditional GET uses stored `ETag`/`Last-Modified`; `304` reuses stored body.
- Month URLs are always built with `url.PathEscape` and validated usernames.

Fixtures live in `backend/testdata/` (real-shaped, captured from the documented API).

## Data Model Notes

Postgres, goose migrations, append-only analyses.

- `players`: lowercase username unique, chess.com player_id, display username, profile JSONB,
  avatar/country/title/status/joined/fetched timestamps.
- `upstream_cache`: URL primary key, etag, last_modified, body, checked_at.
- `game_facts`: unique game URL, player_id + end_time index, compact per-game JSON-free facts,
  `features_version`. No PGNs stored.
- `analyses`: append-only; player_id, schema/scoring/features versions, window JSONB, as_of,
  data_through, result JSONB, insights JSONB, llm model/prompt version, created_at; index for
  latest-per-player.
- `jobs`: queued/running/succeeded/failed, payload/progress JSONB, dedupe key with partial
  unique index on active states, attempts/max_attempts, run_after, locked_by/locked_at.
- `feedback`: message + optional rating + created_at.
- `llm_usage`: request kind, model, tokens, created_at (daily cap accounting).

## Scoring

Pure `internal/analysis`, all thresholds/weights in embedded `scoring.json` and versioned by
`scoring_version` (starts at 1). Metrics carry `{value, n}`. Normalisation maps configured
`[lo, hi]` bounds to `[0,1]` with clamping; small samples use shrinkage
`(n*raw + k*prior)/(n+k)`. Unavailable axes are excluded (never zero-filled). Confidence:
low < 30 analysed games, medium 30–99, high >= 100.

Calibration results and exact bounds are filled in Phase 4 and recorded here.

## AI

- `llm.Client` with `Complete` and `Stream`; Gemini REST client and a deterministic fake.
- Model from `LLM_MODEL` (documented default is a current low-cost Flash-class model, verified
  in Phase 6), API key from `GEMINI_API_KEY` sent in `x-goog-api-key` (never query string).
- Insights use Gemini structured output (`responseMimeType=application/json` + schema), then
  are re-validated in Go: schema shape and every cited metric key must exist in the input.
- Failure path: one retry, then deterministic template insights flagged `ai_generated:false`.
- Prompt version is stored with the analysis. Coach chat is stateless server-side, scoped to
  the supplied analysis, and treats upstream strings as untrusted data (injection tests).
- No key required for the product to work.

## Phase Progress

- [x] Phase 0 — Foundations. Gate: Compose stack healthy (`/readyz` reports postgres up, web 200);
  unit tests, race detector and golangci-lint clean; local API migration applied. Tag pending review.
- [ ] Phase 1 — PubAPI client
- [ ] Phase 2 — PGN and facts
- [ ] Phase 3 — Analysis engine
- [ ] Phase 4 — Persistence, jobs, worker, calibration
- [ ] Phase 5 — Redis, refresh, compare
- [ ] Phase 6 — AI
- [ ] Phase 7 — Frontend
- [ ] Phase 8 — Hardening and demo
- [ ] Phase 9 — Optional RabbitMQ transport (only on request)

Per-phase gate, commit and tag entries are appended as phases complete.

## Review Log

### 2026-12-05 — Phase 0 CodeRabbit round 1 (base 124d520, 16 findings)

All accepted and fixed; no disagreements or deferrals.

- **Critical:** Next.js 15.1.6 had a patched RCE advisory; upgraded to 15.5.29 (latest 15.x
  backport) and regenerated the lockfile. Verified `next build`.
- **Major:** Dockerfile pinned `TARGETARCH=amd64` (breaks ARM builds) -> removed defaults.
  `game_facts.game_url` was globally unique (two analysed players could not share a game) ->
  `UNIQUE (player_id, game_url)` and matching upsert target. Nested `WithTx` could commit
  separately -> nested calls now join the active transaction. Compose published DB/Redis on all
  interfaces -> bound to `127.0.0.1`. `FailJob` could fail another worker's job -> now requires
  `locked_by`. Web rewrite destination was baked at build time -> `API_URL_INTERNAL` build arg
  and Compose build arg. `web/.dockerignore` did not exclude env files -> excluded.
- **Minor:** SQLC drift check now rejects untracked generated files (CI + Makefile); User-Agent
  validation requires an actual email/URL after "contact"; config tests set a full baseline
  environment; feedback limit counts runes not bytes; goose global setters replaced by an
  instance `Provider` with context; enqueue race gets a bounded fresh lookup; docs use host
  ports 3080/8088/5544/6390.
- **Trivial:** migration entrypoints take `context.Context`.

## How To Run

```bash
cp .env.example .env        # fill CHESSCOM_USER_AGENT contact; GEMINI_API_KEY optional
make up                     # postgres, redis, api, worker, web
# web: http://localhost:3080   api: http://localhost:8088
```

Local toolchain (this machine): host Go 1.22.2 plus auto-downloaded Go 1.26 toolchain, Docker 29,
Node 22 installed under `~/.local/node/bin` (not on PATH by default), sqlc/goose/golangci-lint/
govulncheck in `~/go/bin`, CodeRabbit CLI authenticated.

**Ports:** this machine already runs unrelated containers on 3000, 5433 and 8080, and a system
Postgres on 8008. The project therefore uses host ports **web 3080, API 8088, Postgres 5544,
Redis 6390** by default; inside Compose the services still listen on 3000/8080/5432/6379.
These are environment/config details, not product changes.

## Env Vars

| Name | Purpose | Example |
|---|---|---|
| `HTTP_ADDR` | API listen address | `:8080` |
| `DATABASE_URL` | Postgres DSN | `postgres://chesstalk:chesstalk@localhost:5544/chesstalk?sslmode=disable` |
| `REDIS_URL` | Redis URL | `redis://localhost:6390/0` |
| `CHESSCOM_BASE_URL` | PubAPI base | `https://api.chess.com/pub` |
| `CHESSCOM_USER_AGENT` | Required contact UA | `chesstalk/0.1 (contact: you@example.com)` |
| `GEMINI_API_KEY` | Optional LLM key | *(secret)* |
| `LLM_MODEL` | Gemini model | `gemini-2.0-flash` |
| `LLM_DAILY_CAP` | Daily LLM request cap | `100` |
| `CORS_ORIGINS` | Allowed web origins | `http://localhost:3080` |
| `ANALYSIS_WINDOW_MONTHS` | Months considered | `12` |
| `ANALYSIS_MAX_GAMES` | Game cap | `3000` |
| `REFRESH_COOLDOWN` | Per-player refresh cooldown | `1h` |
| `RATE_LIMIT_*` | Per-IP limits | defaults |
| `LOG_LEVEL` | slog level | `info` |

Never put real secrets in this file.

## BLOCKED: needs human

- None yet. Network access to Chess.com and the Gemini API works from this machine. A real
  `GEMINI_API_KEY` is not available; AI runs against the fake/fallback in tests and degrades
  gracefully locally.

## Known Issues / Tech Debt

- Phase 0 only at time of writing.

## Open Questions

- Confirm Chess.com terms for a public portfolio site that caches and displays derived public
  data (attribution + not-affiliated notice included from day one).
- Confirm the contact address to embed in the production `CHESSCOM_USER_AGENT`.
- Confirm whether the demo should stay local or be hosted; hosting is deferred by the prompt.
- The prompt assumes ports 3000/8080; this machine has conflicts, so local Compose defaults to
  3080/8088. Confirm that is acceptable for the demo (the app remains 12-factor and can move to
  3000/8080 with Compose overrides).

## Changelog

- **2026-12-05 — Phase 0 foundations.** Go module, validated env config, slog, stdlib router with
  request ID/recovery/access log/CORS/security headers, health and readiness, embedded goose
  migration, SQLC schema/queries/store, Compose (postgres, redis, api, worker, web), multi-stage
  images, Next.js shell with bundled OFL fonts and the wooden-board design tokens, Makefile,
  golangci config, CodeRabbit config, GitHub Actions, README. Why: a tested, runnable base so
  later phases only add domain code.
- **2026-12-05 — Phase 0 review fixes.** Addressed all 16 CodeRabbit findings (Next.js advisory,
  Docker architecture, per-player game uniqueness, nested transactions, job ownership, loopback
  ports, build-time web proxy, SQLC drift, context/UA validation, rune limits). Why: close the
  security and data-integrity gaps before building on the foundation.
- **2026-12-05 — Project context created.** Captured architecture, decisions, API quirks,
  data model, scoring and AI plans before writing code.
