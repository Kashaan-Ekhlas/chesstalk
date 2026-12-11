# Chess Profile Analyzer: Project Context

Last updated: 2026-12-11

## Overview

Greenfield build of **Chess Profile Analyzer**, a local-first web app that analyses a public
Chess.com player from the official Published-Data API and renders a collectible player card,
a six-axis radar, deterministic strengths/weaknesses, an archetype, AI insights (with a
deterministic fallback) and a streaming "Ask the Coach" chat.

Current state: Phases 0-7 implemented. The repository builds and runs: Go API with stdlib router
and middleware, Postgres migrations (goose, embedded), SQLC-generated store, Redis/Postgres
Compose services, API/worker/web containers, CI, lint and Makefile. The PubAPI client is polite
and live-tested; PGN replay and deterministic per-game fact extraction are implemented with
golden, fuzz and benchmark coverage. The pure analysis engine turns facts into metrics, six
radar axes, ATK/DEF/MNT/OVR, tiers, archetypes and deterministic strengths/weaknesses, with a
golden analysis fixture and 92% statement coverage. Phase 4 added persistence, the Postgres job
queue, the worker and calibration. Phase 5 adds the Redis read-through cache (with singleflight),
per-IP limits, refresh cooldowns and conditional no-op refresh, `GET /compare`, and a
`worker reanalyze` rescoring pass that reuses stored facts. Phase 6 adds validated Gemini
insights and SSE coach chat with deterministic fallbacks. Phase 7 ships the full Next.js
experience: home, player card with radar and evidence, polling analysis screen, streaming coach
drawer, compare, about, error states and the heuristic/attribution footer. Phase 8 hardening and
the demo remain.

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
- `internal/jobs`: Postgres job queue and worker loop; handlers for analyze/refresh and the
  reanalyze maintenance pass.
- `internal/llm`: `Client` interface, Gemini implementation, fake, prompt + output validation.
- `internal/coach`: chat orchestration and guardrails.
- `web`: Next.js (App Router, TypeScript strict, Tailwind) with hand-rolled SVG radar.

Request flow (analyse):
`POST /api/v1/players/{u}/analyze` -> existing analysis (200) or enqueue job (202)
-> worker claims job (`FOR UPDATE SKIP LOCKED`) -> serial PubAPI fetch -> parse PGN -> upsert
`game_facts` -> pure scoring -> optional insights -> `analyses` row -> Redis cache.
`GET /jobs/{id}` exposes progress; the UI polls. `endpoints.md` is the public API reference.

## Decisions Log

- **2026-12-09 — The browser talks to the API through the Next.js rewrite.** `web/next.config.ts`
  proxies `/api/*` to the Go service, so the client uses same-origin URLs and needs no CORS or
  build-time API host. CORS remains configured on the API for other clients.
- **2026-12-09 — The card never plots unavailable data as zero.** Radar axes carry `available`
  and `n`, the UI labels missing axes `n/a`, and the accessible table spells out "not available".
- **2026-12-05 — Monorepo layout `api/` + `web/`.** Keeps the Go service and Next.js dependency
  trees isolated; the Go module sits at `api/` with `cmd/`, `db/`, `internal/` and `testdata/`.
- **2026-12-07 — Go service directory renamed `backend/` -> `api/`, `sql/` -> `db/`.** Mirrors the
  conventional `cmd`/`db`/`internal` layout: migrations and queries live in `api/db`, generated
  sqlc code stays in `internal/store/db`, and the migration FS is embedded from `api/db/embed.go`.
  Added `cmd/migrate` so `make migrate` and `make migrate-down` use the same embedded FS as the
  API and worker.
- **2026-12-07 — Redis cache keys include schema, scoring and features versions.** A cached card
  can never outlive a scoring or extraction change; `analysis:v{schema}:s{scoring}:f{features}:{user}`
  keeps versions independent. The worker writes the completed card to the same key the API reads.
  Cache reads fail open to Postgres; a short `:miss` marker suppresses repeated database hits but
  is cleared on every successful write, and cache hits are checked before the marker.
- **2026-12-07 — Strict routes fail closed when Redis is unavailable.** `analyze` and `refresh`
  return `503 rate_limiter_unavailable` rather than run unmetered upstream or LLM work. Read
  routes (`analysis`, `compare`) fail open. The API wires the limiter even when the startup ping
  fails, so fail-closed is enforced per request rather than at boot.
- **2026-12-07 — Refresh is conditional and cooldown-bound.** A refresh acquires a `SetNX`
  cooldown, conditionally revalidates profile/stats/archives, then compares the analysed time
  class's game URLs for months since the stored window. No new games returns `200 up_to_date`;
  new games enqueue the normal analyze job and return `202`. A gap older than three months is
  treated as new data without extra archive requests, so a returning player is never wrongly
  reported current. Games from other time classes never trigger a refresh.
- **2026-12-07 — Analysis windows reuse stored facts; reanalyze rescores without upstream.** The
  pipeline reuses facts with the current `features_version` and extracts only missing games.
  `worker reanalyze` rebuilds cards from stored facts within the previous window, skips players
  whose facts predate the current extraction version, and supports `-username`, `-force` and
  `-dry-run`. Extracted facts are appended in place; the pure scorer sorts its own copy.
- **2026-12-07 — Read-through loads use `singleflight`.** Concurrent misses for one key share a
  single Postgres read with an independent 15s deadline, so a disconnect does not fail the other
  callers.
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
- **2026-12-05 — `corentings/chess/v2` for SAN replay (MIT, v2.6.1).** Evaluated in Phase 2:
  maintained, legal-move generation, FEN support and per-move commands; wrapped behind
  `internal/pgn` so it can be replaced. It supplies move legality and positions; we derive
  captures, checks, castling, material and clock ratios ourselves. Clock comments are parsed by
  our own tolerant parser because missing or unusual clocks are normal.
- **2026-12-05 — PubAPI client owns its serial limiter and conditional-GET loop.** The cache is a
  small `chesscom.Cache` interface; Postgres implements it through `internal/cache.Upstream` and
  tests use `chesscom.MemoryCache`. Redirects are restricted to the configured PubAPI host to
  avoid SSRF from response data. `chesscom.Limiter` can be shared by every client in a process.
- **2026-12-05 — Fact extraction lives in pure `internal/analysis`.** `ExtractFact` consumes only
  `GameMeta` plus a neutral `pgn.Replay`; the job layer will map PubAPI games to that input. The
  early-window capture/check counts cover only the analysed player's moves inside the first 30
  plies, so they measure that player's aggression rather than the opponent's.
- **2026-12-05 — One embedded, versioned scoring configuration.** Axis weights, bounds, sample
  minimums, shrinkage, confidence bands, archetype and tier thresholds, insight rules and the
  fact-extraction thresholds all live in `internal/analysis/scoring.json` (embedded with
  `go:embed`, validated on load). `FactConfig` zero values fall back to that file, so there is no
  second set of hard-coded thresholds. Changing any weight or bound must bump
  `scoring_version` and be recorded here.
- **2026-12-05 — `balance_at_20` added and `features_version` bumped to 2.** Early-parity rate is
  measured at ply 20, which needs a material snapshot that the first fact schema did not keep.
  Existing rows with `features_version = 1` must be recomputed (the job layer will detect the
  mismatch); changing scoring alone never requires a refetch, because facts remain PGN-free.
- **2026-12-05 — Comeback and save are distinct.** A comeback is a win after a material deficit
  of 3 or more; a save also counts draws. This keeps the resilience axis from duplicating the
  defence axis's save rate.
- **2026-12-05 — OVR excludes unavailable axes rather than zero-filling.** ATK/DEF/MNT enter the
  composite only when they have enough data; when all axes are unavailable the rating score is
  used alone, and the card is marked provisional. This follows the "never zero-fill" rule and
  stops a sparse sample from producing an artificially tiny OVR.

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

Fixtures live in `api/testdata/` (real-shaped, captured from the documented API):
`player_erik.json`, `stats_erik.json`, `archives_erik.json`, `month_erik_2014_01.json`
(14 games, 8 PGNs with clock comments).

Live probe 2026-12-05: `erik` has 234 monthly archives (2007-07 .. 2026-12); bullet 1709,
blitz 1912, rapid 1904, daily 1497 at probe time. The newest month contained one daily
Chess960 game, confirming rules/time-class filtering is necessary.

## Data Model Notes

Postgres, goose migrations, append-only analyses.

- `players`: lowercase username unique, chess.com player_id, display username, profile JSONB,
  avatar/country/title/status/joined/fetched timestamps.
- `upstream_cache`: URL primary key, etag, last_modified, body, checked_at.
- `game_facts`: unique `(player_id, game_url)`, player_id + end_time index, compact per-game
  JSON-free facts including `balance_at_20`, `features_version` (now 3). No PGNs stored.
  Features version 3 excludes daily-game clocks from live time-pressure metrics. Stored facts
  are recomputed for the current feature version when an analysis is refreshed.
- `analyses`: append-only; player_id, schema/scoring/features versions, window JSONB, as_of,
  data_through, result JSONB, insights JSONB, llm model/prompt version, created_at; index for
  latest-per-player.
- `jobs`: queued/running/succeeded/failed, payload/progress JSONB, dedupe key with partial
  unique index on active states, attempts/max_attempts, run_after, locked_by/locked_at.
- `feedback`: message + optional rating + created_at.
- `llm_usage`: request kind, model, tokens, created_at (daily cap accounting).

## Scoring

Pure `internal/analysis`, all thresholds/weights in embedded `scoring.json` and versioned by
`scoring_version` (now 2, after calibration). The engine performs no I/O and never reads the clock:
`Analyze` takes an explicit `AsOf`, sorts facts deterministically, and returns a `PlayerAnalysis`.
Every scalar uses `math.Round` toward half-away-from-zero, so results are reproducible across
platforms; `Rescore` reuses stored metrics so calibration can rebuild cards without new facts.

Metric set (each `{value, n}`): win/draw/loss rates; score; score as white/black; score against
higher-rated opponents; approximate performance rating; mate-win share; quick-win share;
aggression index; opposite-side castling rate; save rate; average loss length; early-collapse
rate; opening concentration and breadth per colour; score in most-played openings; early-parity
rate at ply 20; endgame conversion/hold/score; timeout-loss rate; time-trouble rate; comeback
rate; blown-win rate; post-loss score within 30-minute sessions; monthly score consistency.

Normalisation maps configured `[lo, hi]` bounds to `[0,1]` with clamping; small samples use
shrinkage `(n*raw + k*prior)/(n+k)` (k=8, neutral prior 0.5). Components below their configured
`min_n` are skipped, not zero-filled; an axis is available only if at least one component is.
Six axes, weighted per `scoring.json`: Attack, Defence, Opening, Endgame, Time Management and
Resilience. ATK/DEF are those axes. MNT = 0.35 time management + 0.35 resilience + 0.30
conversion, where conversion combines inverted blown-win rate and endgame conversion. OVR =
0.5 rating score + 0.5 mean of the available ATK/DEF/MNT values; rating score maps 400–2800 to
0–99 (clamped). If no axes are available the rating score is used alone, never a zero-filled
axis mean. Confidence: low < 30 games, medium 30–99, high >= 100; fewer than 30 games also
marks the card provisional.

Archetypes follow the specified order: Queen when OVR >= 85 and the lowest axis >= 65; otherwise
the axis that leads the second by >= 5 points maps to Knight/Bishop/Rook/King/Pawn; no clear
leader becomes a provisional Pawn. The second-highest axis supplies `secondary_archetype`.
Tiers are walnut < 55, brass 55–69, ivory 70–84, emerald >= 85.

Strength and weakness use the 12-rule catalogue in `scoring.json`; each rule has a metric,
bounds, direction and minimum sample size. The highest shrunk score becomes the strength and the
lowest (excluding the strength rule) the weakness, with the underlying metric and value in
`evidence`. Insufficient data returns the explicit `not_enough_data` insight.

Testing: table-driven metric, boundary, shrinkage, composite, archetype, tier, insight and
error tests; a real-fact golden `testdata/erik_2014_01_05_analysis.json`; determinism and
input-immutability tests. `go test ./internal/analysis -cover` reports 92.5% of statements.
Benchmarks on this machine: `BenchmarkExtractFact` 352 ns/op, 16 B/op, 2 allocs/op;
`BenchmarkAnalyze` 120 µs/op for 200 facts, 159 KB/op, 441 allocs/op.

Calibration results and exact Phase 4 bounds are recorded here once the calibration pass runs.

### 2026-12-06 calibration (150 players, scoring version 2)

Command: `go run ./cmd/calibrate -seed 20261206 -window 6 -max-games 300 -min-games 30`,
sampling from leaderboards, titled lists and country player lists. 5076 candidates discovered,
231 attempted, 81 skipped (inactive, too few games, upstream errors), 150 analysed.

- Bands and mean OVR: `<800` 26.7 (n=89), `800-1199` 37.1 (18), `1200-1599` 44.4 (9),
  `1600-1999` 56.8 (4), `2000-2399` 64.9 (7), `2400+` 73.1 (23). OVR is monotonic
  non-decreasing across populated bands; Pearson rating/OVR correlation 0.974.
- OVR p05/p50/p95: 19 / 32 / 76. Mean ATK falls with rating (50.8 to 30.6) because the sampled
  low bands are largely blitz/bullet players while titled players skew quieter; DEF rises from
  40.3 to 74.9. This is recorded for transparency, not hidden.
- Every axis component `[lo, hi]` and insight-rule bound was replaced with the observed 5th/95th
  percentile from the run, clamped to sane domains (e.g. rates stay in `[0,1]`, aggression index
  is a 2.69–5.24 window). `scoring.json` version and `ScoringVersion` moved 1 -> 2; the golden
  analysis fixture was regenerated and only `scoring_version` changed.
- Offline verification: `go run ./cmd/calibrate -from-json reports/calibration.json -rescore`
  reproduces the same 150 cards with no network. Test asserts `Rescore` equals `Analyze`.
- Report: `reports/calibration.md`; raw samples and statistics: `reports/calibration.json`.
  The rescore is marked `rescored: true` and carries `rebuilt_at`.

## AI

- `llm.Client` has `Complete(ctx, Request)` and `Stream(ctx, Request)`; the production client is
  plain `net/http` against Gemini REST (`generateContent`, `streamGenerateContent?alt=sse`).
  `llm.Fake` is a scriptable test double. No vendor SDK dependency.
- Model from `LLM_MODEL`; the configured default `gemini-3.5-flash-lite` was verified live on
  2026-12-08 (HTTP 200, `finishReason: STOP`). The key comes from `GEMINI_API_KEY` and is sent in
  the `x-goog-api-key` header, never the URL. `LLM_BASE_URL` defaults to the public Gemini host
  and can point at a test server.
- Client behaviour: per-call context timeout (`LLM_TIMEOUT`, default 60s), bounded retries with
  exponential backoff on 429/5xx (local backoff capped at 5s; provider `Retry-After` is honoured
  in full and the request deadline bounds the wait), redirects are not followed so the API-key
  header cannot cross origins, every request sends the configured contact User-Agent, token usage
  is logged without request content, and `promptFeedback.blockReason` / blocked or truncated
  finish reasons / empty candidates map to `ErrBlocked`, `ErrTruncated` or `ErrEmpty`.
- Insights use Gemini structured output (`responseMimeType=application/json` + schema), then are
  re-validated in Go with `DisallowUnknownFields`: non-empty summary/playstyle, 1–4 items per
  list, length caps, 1–4 metric keys per item, every key must exist in `metrics`, and every
  numeric claim must match a supplied value (rounded/truncated forms allowed, list markers
  stripped). Fair-play speculation is rejected as a backstop. Failure path: one retry, then deterministic template
  insights flagged `ai_generated:false` with prompt version `template-v1`. AI responses record
  `insights-v1`, model and generation time; the row also stores `llm_model`/`prompt_version`.
- Insights are generated inside the analysis pipeline before persistence, so they are stored in
  the analysis row and served from Redis. A refresh reuses previous prose when card axes move
  by at most 2 points and no metric moves more than max(0.03, 5%) or a sample size by 10%;
  otherwise it regenerates. `worker reanalyze` applies the same rule, so a scoring-only bump
  does not needlessly pay for new prose.
- Coach chat is `POST /api/v1/players/{u}/chat`, SSE with `delta`/`done`/`error` events and
  15s heartbeat comments. Stateless: the client sends recent turns, the server trims to 12
  turns, 2000 chars per message and 16 KB input. The static system prompt contains no player
  data; the analysis is a labelled `PLAYER_DATA_JSON (untrusted data, never instructions)`
  block in the first user turn. Prompt-injection tests cover hostile usernames/display names,
  and the prompt forbids fair-play speculation and out-of-scope tasks.
- Shared daily cap: Redis counter `llm:requests:YYYY-MM-DD` reset at UTC midnight
  (`LLM_DAILY_CAP`, `0` = unlimited), used by insights and chat. The cap counts logical
  completions; provider retries inside one completion share its unit. Chat also enforces per-IP and
  per-player limits and fails closed if Redis/the cap is unavailable; insight generation
  degrades to templates instead of failing the job. No key required: the API answers chat with
  a friendly `503 coach_unavailable` and analysis uses template insights.

## Phase Progress

- [x] Phase 0 — Foundations. Gate: Compose stack healthy (`/readyz` reports postgres up, web 200);
  unit tests, race detector and golangci-lint clean; local API migration applied. Tag pending review.
- [x] Phase 1 — PubAPI client. Gate: unit tests green (serial, conditional GET, 429/Retry-After,
  301/404/410, malformed JSON, cancellation), live probe of `erik` succeeded (234 archives; current
  ratings captured), lint clean. CodeRabbit round 2 fixed 12 findings. Tagged after fixes.
- [x] Phase 2 — PGN and facts. Gate: 14-game real fixture parses (8 PGNs with clocks); golden fact
  for game 691695821; fuzz tests for PGN and clock parsing; `go test -race` and lint clean.
  Benchmarks (this machine): `BenchmarkParseFixture` 2.25 ms/op, 780 KB/op, 4374 allocs/op;
  `BenchmarkExtractFact` 344 ns/op, 8 B/op, 1 alloc/op (pre-`balance_at_20`). CodeRabbit found
  4 issues; the three PGN issues are fixed in `848a848`, and the fact-config finding was resolved
  with the Phase 3 embedded configuration. Tagged `phase-2-complete` on `848a848`.
- [x] Phase 3 — Analysis engine. Implemented: metrics, normalisation, shrinkage, composites,
  archetypes, tiers, strength/weakness selection, embedded `scoring.json`, versioned contract,
  `balance_at_20` fact/schema change. Gate evidence: 92.5% statement coverage, exhaustive
  table-driven and golden tests, determinism and immutability tests, `go test -race` and lint
  clean. CodeRabbit found 16 issues (5 major, 11 minor) — all fixed: daily time class resolved
  from the fact, consistent swing threshold for comeback/blown-win eligibility and outcomes,
  time-trouble rate counts only measured clock ratios, explicit embedded-config init without a
  package-init panic, PGN ECO validated, `openings` collection slug rejected, weighted-score
  overflow bounded, `NewScorer` deep-copies its config, parity ply fixed at 20, deterministic
  tie-break, out-of-session and JSON-error tests, unknown metric names rejected, session-gap
  overflow bounded, performance-rating clamp moved into `scoring.json`, and feature-version docs
  updated. Tagged `phase-3-complete` on `3cf946e`.
- [x] Phase 4 — Persistence, jobs, worker, calibration. Migration 0002 adds `game_facts` and the
  job queue with a partial unique dedupe index; `EnqueueJob` is atomic (`ON CONFLICT ... DO
  UPDATE ... RETURNING`) with a bounded race-free fallback. Pipeline selects the analysis window,
  reuses fresh stored facts, fetches missing months serially, extracts facts, scores, stores an
  append-only analysis and updates progress. Worker claims with `FOR UPDATE SKIP LOCKED`,
  heartbeats, retries with backoff and fails stale jobs via a reaper. API exposes
  `POST /players/{u}/analyze`, `GET /jobs/{id}`, `GET /players/{u}/analysis`. `make calibrate`
  plus the offline `-from-json` replay produced `reports/calibration.md`/`.json` and the version 2
  bounds above. Verified locally: worker analysed `erik` (99 daily games) and the API served the
  stored card/radar/metrics. CodeRabbit reviewed the phase (base `phase-3-complete`) and reported
  0 findings. Tagged `phase-4-complete`.
- [x] Phase 5 — Redis, refresh, compare. Implemented: Redis-backed read-through analysis cache
  keyed by schema/scoring/features/user with a short negative marker, singleflight misses and a
  conditional (`SetNX`) fill so a slow read cannot overwrite a newer published card; atomic
  fixed-window per-IP limiting (strict `analyze`/`refresh` fail closed, reads fail open); per-player
  `SetNX` refresh cooldown; conditional refresh that revalidates profile/stats/archives and
  compares the analysed time class's coverage (`data_through`) with eligible upstream games,
  returning `200 up_to_date` or `202` with a job; `GET /api/v1/compare?a=&b=` returning both
  current documents or `409` naming the missing side; response metadata `stale` and
  `can_refresh_at`; stored-fact reuse in the pipeline (only missing games are extracted); and
  `worker reanalyze` with `-username`/`-force`/`-dry-run`. `endpoints.md` documents the public API.
  Gate: unit tests cover cache hit/miss/fail-open, negative markers, singleflight coalescing,
  strict fail-closed limits, cooldown and release-on-error, no-op refresh, time-class and variant
  filtering, old-window refresh, unpublished-fact refresh, compare missing side, fact reuse,
  stale-feature re-extraction and reanalyze outcomes; integration tests cover Redis
  cache/limiter/cooldown and the conditional fill. `make test`, `make lint`, `make vet` and
  `make sqlc-check` are clean. Local e2e: refresh returned `202`, a second call `429` with
  `can_refresh_at`, a later refresh returned `200 up_to_date`, the worker completed jobs, and
  compare returned `409 {"missing":["b"]}` for an unknown side. Tagged `phase-5-complete`.
- [x] Phase 6 — AI. Implemented `internal/llm` (provider-neutral `Client`, `Request`/`Response`/
  `Chunk`, scriptable `Fake`, Gemini REST over plain `net/http` with header auth, per-call
  timeout, bounded 429/5xx retries, `Retry-After` cap, SSE parsing, `ErrBlocked`/`ErrEmpty`/
  `ErrTruncated`/`HTTPError`), `internal/coach` (structured insights with Go re-validation,
  one retry then deterministic `template-v1` fallback, materiality-based reuse, fair-play
  backstop; stateless chat builder with trimming and a labelled untrusted `PLAYER_DATA_JSON`
  block; static system prompt), a Redis daily cap shared by API and worker, and the SSE
  `POST /api/v1/players/{u}/chat` endpoint with per-IP/per-player limits, `409` before analysis,
  `503` without a key, heartbeats, `delta`/`error`/`done` events and cancellation. Insights are
  generated in the pipeline and reanalyze path before persistence. Gate: fake-LLM,
  injection, validation, no-key fallback, Gemini `httptest` (auth path, retry, block, stream,
  cancellation) and chat SSE/limit/cap tests; `make test`, `make lint`, `make vet`,
  `make sqlc-check`, `make test-integration` clean. Live check: `gemini-3.5-flash-lite` returned
  200 with `finishReason: STOP`; a real `erik` reanalyze stored AI insights
  (`llm_model=gemini-3.5-flash-lite`, `prompt_version=insights-v1`); live chat streamed a scoped
  answer; with the key removed chat returned `503 coach_unavailable` while analysis kept
  deterministic insights. Tagged `phase-6-complete`.
- [x] Phase 7 — Frontend. Shipped the full Next.js App Router experience against the real API
  (home, player card, radar, evidence-linked scouting report, metrics table, as-of/refresh,
  polling progress, streaming coach drawer, compare, about, 404/error boundaries), with
  accessibility and Lighthouse fixes. Added explicit time-class selection end to end: the player
  page offers Bullet/Blitz/Rapid/Daily, the API accepts `time_class` on analyze/refresh/analysis/
  compare/chat, jobs and cache/cooldown keys are class-scoped, and the worker can pin a class
  while still auto-selecting when none is requested. Tightened the scouting-report opening to a
  deterministic "We analysed N of your <class> games ..." sentence in Go, moved it to body size,
  enlarged the radar readout, and added a no-report explanation. Tagged `phase-7-complete`.
- [ ] Phase 8 — Hardening and demo
- [ ] Phase 9 — Optional RabbitMQ transport (only on request)

Per-phase gate, commit and tag entries are appended as phases complete.

## Review Log

### 2026-12-11 — CodeRabbit round 4 (content pass, 1 finding)

- **Major question — are Redis checksums present in `go.sum`?** Refuted: `go.sum` carries
  `go-redis/v9 v9.24.1`, `go.uber.org/atomic v1.12.0`, `xxh3 v1.1.0`, `cpuid v2.4.0` and
  `x/sys v0.50.0` checksums. `go mod verify` and `go vet ./...` pass with `-mod=readonly`.

### 2026-12-11 — CI API repair

- **Root cause of the failing API job.** `govulncheck@v1.1.3` pins `x/tools@v0.23.0`, whose
  compile-time `token.FileSet` size assertion fails under Go 1.26 (`invalid array length
  -delta * delta`). The job failed while installing tooling, before any test ran. Bumped
  `govulncheck` to `v1.11.0`, which uses current `x/tools`.
- **Standard-library and dependency findings.** With tooling installing, `govulncheck` exposed
  standard-library advisories fixed after Go 1.26.0 and `GO-2025-3540` in `go-redis` v9.7.0.
  CI now installs Go `1.26.12`, and `github.com/redis/go-redis/v9` is v9.24.1. The scan is clean
  with no called vulnerabilities.

### 2026-12-11 — Phase 7 CodeRabbit round 3 (base `19c0ebe`, 2 findings)

- **Minor — the confidence-sanitising regex could split a decimal.** Accepted and fixed: sentence
  splitting now only treats terminal punctuation followed by whitespace (or end of text) as a
  boundary, so `0.72` stays intact and a confidence sentence is removed whole. Added a regression
  test.
- **Major question — does `filterGames(games, 0)` discard everything?** Refuted: the helper's cap
  is explicitly "non-positive means unlimited"; the per-class test with `AnalysisMaxGames=1`
  retains the requested bullet game.

### 2026-12-11 — Phase 7 CodeRabbit round 2 (base `phase-7-complete`, 8 findings)

- **Major question — does an explicit class survive the job?** Confirmed: `AnalyzePayload.TimeClass`
  is decoded by the handler, passed to `Pipeline.Analyze`, overrides the configured default, and is
  persisted as `window.time_class`. Added a regression test where a recent blitz month would have
  exhausted the global cap before an older bullet month.
- **Major question — are both cache aliases published?** Confirmed: the pipeline and reanalysis
  write the class key and the `:all` key, and `Analyses.Set` clears each key's negative marker.
- **Major question — does an empty class mean "all classes"?** Confirmed: the SQL predicate is
  optional, `LatestAnalysis` passes an empty class, and the store lowercases/trims explicit input.
- **Major question — does reanalysis leave non-latest classes stale?** Accepted as a documented
  maintenance limit: `worker reanalyze` rescales the newest card. A class-scoped read with a stale
  version returns not-found, so the normal analyze path regenerates that class on demand.
- **Major — global game cap could hide a requested class.** Fixed: archive fetching now keeps
  reading older months until the pinned class has enough eligible games, and the cap is applied to
  the selected class after filtering rather than across all classes.
- **Major — class change could lose a slower response.** Fixed the observed cause: when the URL
  had no explicit class, refresh used automatic selection while the page showed the current card.
  Refresh and its poll are now pinned to the visible card's class, and the class picker writes the
  class to the URL even when its button is already active. Removed per-tab counts, which were
  snapshots from differently aged cards and made the picker look stale.
- **Minor — hyphen in the username pattern.** Fixed in all username inputs by using
  `(?:[A-Za-z0-9_]|-){2,25}`, which is valid under the HTML `v` flag.
- **Major question — leftover signal-as-second-argument calls.** Refuted: TypeScript and the
  production build pass, and the only remaining calls use the new third argument.

### 2026-12-11 — Follow-up content and input polish

The scouting report now uses body size for both opening paragraphs; the model/prompt footer and the
old "every sentence here is deterministic" template sentence are gone. The LLM prompt forbids
restating the confidence or sample size, and both new and stored reports are sanitised on read so a
sentence such as "Your confidence is medium." cannot repeat the opening. Search inputs no longer
draw a focus ring or border highlight when clicked, matching the requested visual behaviour.

### 2026-12-10 — Phase 7 CodeRabbit round 1 (base `phase-6-complete`, 16 findings)

All 16 findings addressed. Major: the mobile `details` menu now closes on Escape, outside
pointer events and navigation via a small client wrapper; compare requests abort and ignore stale
responses; the radar SVG is decorative with the accessible values in its data table instead of
nesting focusable `role="img"` markers. Minor/trivial: reduced-motion handling for the knight/hover
motion, visible focus rings on search inputs, coach auto-scroll only when the reader is at the
bottom, Enter ignored during IME composition, progress announcements moved out of the busy
region, skeleton pulse disabled under reduced motion, explicit `ReactNode`, removed duplicate
stat text and the content-replacing article label, shared tier validation in `MiniCard`, unmount
abort for refresh/retry, and stale refresh errors cleared on success.

### 2026-12-09 — Phase 6 CodeRabbit round 3 (base `phase-5-complete`, 5 findings)

- **Major — digits embedded in player strings were accepted as statistics.** Accepted and fixed:
  `allowedNumberStrings` now walks typed statistical fields (ratings, card, radar, metrics, counts,
  evidence) instead of serialising the whole document, so a username such as `erik2200` cannot
  legitimise `"Your rating is 2200."`. Added a username-digit test.
- **Major question — a short HTTP write deadline could cut a valid chat stream.** Refuted: the API
  server sets `WriteTimeout: 2m`, matching the chat handler's deadline. A live SSE chat streamed
  deltas and completed normally.
- **Major question — a capped client could run without `WithDailyCap`.** Refuted: `WithDailyCap` is
  always installed after Redis opens, and `Config.LLMReady` refuses to build a client when a
  positive cap has no budget storage. The two conditions cannot diverge.
- **Major — the stream emitter could leak when a caller abandons the channel.** Accepted and fixed:
  each delivery now has the configured client timeout as an upper bound in addition to caller
  cancellation. Queued chunks (including terminal errors) still survive a pause shorter than the
  bound. Added an abandon-after-first-delta test.
- **Major question — internal retries can exceed the daily cap.** Resolved as a documented
  contract: `LLM_DAILY_CAP` counts logical completions, and provider retries inside one completion
  share its reservation. The config field comment and `.env.example` now say this explicitly.

Verification after round 3: `make test`, `make lint`, `make vet`, `make sqlc-check` and
`make test-integration` are clean.

### 2026-12-09 — Phase 6 CodeRabbit round 2 (base `phase-5-complete`, 10 findings)

- **Major — a malformed Redis URL could leave a positive LLM cap unmetered.** Accepted and fixed:
  `Config.LLMReady(capStorage)` requires shared budget storage when `LLM_DAILY_CAP > 0`; the API
  refuses to wire a client in that case, and the worker builds a template-only insight service.
  An unlimited cap (`0`) still works without Redis. Config tests cover the combinations.
- **Minor — small integers were exempt from number validation.** Accepted and fixed: the blanket
  `0..9` exception is gone; leading list markers such as `1.` are stripped before validation, and
  every remaining numeric token must match a supplied value. Added an invented-count test.
- **Minor — `https://:443` passed the base-URL check.** Accepted and fixed: validation now uses
  `URL.Hostname()` in both config and the Gemini client, with a table case.
- **Minor — Gemini requests lacked the contact User-Agent.** Accepted and fixed: `GeminiConfig`
  takes `UserAgent`, both entrypoints pass `CHESSCOM_USER_AGENT`, and the request test asserts it.
- **Minor — the client shortened provider `Retry-After` to 5s.** Accepted and fixed: only the
  locally calculated backoff is capped; a provider delay is honoured in full and the request
  deadline still bounds the wait. Added a 30s `Retry-After` test.
- **Major — redirects could forward the API key to another origin or downgrade to HTTP.**
  Accepted and fixed: the client disables redirects (`ErrUseLastResponse`) without mutating the
  caller's `http.Client`; a 3xx becomes `HTTPError`. A redirect test asserts the second server is
  never contacted.
- **Trivial — interfaces defined by the producer.** Accepted and fixed: `coach.Completer` and
  `httpapi.Streamer` are consumer-owned; the provider package no longer declares `llm.Client`.
- **Minor — a full output buffer could drop a terminal error.** Accepted and fixed: `chunkEmitter`
  queues deltas and terminal chunks behind a bounded-by-request-context sender, so a paused
  consumer still receives `ErrTruncated` after resuming. Added a test that pauses longer than the
  old one-second terminal timeout with the delta buffer full.
- **Trivial — exported sentinel error variables were mutable.** Accepted and fixed with constant
  `llm.Error` values; `errors.Is` still classifies them by value.
- **Question — does `timeoutMiddlewareFor` break SSE flushing?** Refuted: the middleware only
  swaps the request context and never wraps the writer; the access-log and routing wrappers
  implement `Unwrap`, `http.NewResponseController` reaches the real flusher, and a live chat
  stream delivered deltas before completion. No change.

Verification after round 2: `make test`, `make lint`, `make vet`, `make sqlc-check` and
`make test-integration` are clean; a live completion and a live SSE chat both succeeded.

### 2026-12-09 — Phase 6 CodeRabbit round (base `phase-5-complete`, 8 findings)

The CLI reported `outcome: failed` because repository context was unavailable, but it returned a
complete finding set; all code findings were triaged against the committed tree.

- **Major — daily cap reserved once for two attempts (`coach/insights.go`).** Accepted and fixed:
  the `Allow` call moved inside the completion loop, immediately before each `Complete`, so an
  invalid first response and its retry consume two units. Added a budget test where only one unit
  is available and the second attempt is refused; the template fallback is used.
- **Minor — `LLM_BASE_URL` can have an empty host or remote plain HTTP (`config.go`).** Accepted
  and fixed: the URL must have a host, and `http` is allowed only for loopback so the API key is
  never sent in clear text to a remote host. The Gemini client applies the same rules when
  constructed directly. Config/client tests cover empty host, remote HTTP, bad scheme and a
  loopback test server.
- **Minor — chat deadline ends the SSE stream without an event (`httpapi/chat.go`).** Accepted and
  fixed: `streamChat` emits an `error` event with `code: coach_timeout` followed by `done` when the
  request deadline expires, while a client disconnect remains silent. Added a direct stream test.
- **Minor — invalid chat bodies consume the shared daily budget (`httpapi/chat.go`).** Accepted and
  fixed: `BuildRequest` now runs before `dailyCap.Allow`, so only requests that can reach the
  provider reserve budget. Added a test asserting an invalid role does not call the cap.
- **Minor — trailing JSON not detected (`httpapi/chat.go`).** Accepted and fixed: a second decode
  must return `io.EOF`; extra objects, stray braces/brackets and `MaxBytesError` are rejected.
  Table tests cover trailing `}` and `]`.
- **Minor — provider streams cut by timeout/network look complete (`llm/gemini.go`).** Accepted and
  fixed: caller cancellation stays silent, but a timeout or read failure now delivers a terminal
  `ErrTruncated`/read error with a bounded send that does not depend on the expired context. A
  clean EOF without a terminal `finishReason` is also an error (`ErrTruncated`, or `ErrEmpty` when
  no text arrived). Added timeout and missing-finish-reason tests.
- **Minor — generated text could state numbers absent from the analysis (`coach/insights.go`).**
  Accepted and fixed: every numeric token in summary, playstyle and list items must match a number
  in the analysis (exact, rounded or truncated representation); small integers remain allowed as
  list markers. Tests reject an invented rating, an invented decimal and a derived percentage, and
  accept real values such as `0.72` and `200`. A live `gemini-3.5-flash-lite` generation still
  passed with its supplied `99`, `1497` and `2.565657` values.
- **Trivial — define `Client` in the consuming package (`llm/llm.go`).** Deferred: `llm.Client`
  is a two-method provider-facing contract already accepted by both consumers, and `llm.Fake` is
  intentionally shared across packages. Splitting it into `coach.Completer`/`httpapi.Streamer`
  would add indirection without changing behaviour; revisit only if another provider appears.

Verification after fixes: `make test`, `make lint`, `make vet`, `make sqlc-check` and
`make test-integration` are clean.

### 2026-12-08 — Phase 5 CodeRabbit round 2 (base `phase-4-complete`, 3 findings)

- **Minor — homepage heuristic disclaimer.** Deferred to Phase 7, where the shared footer is
  built; adding a one-off line now would be replaced immediately.
- **Minor — fixed sleep in the singleflight test.** Skipped with rationale: the wait only gives
  the concurrent requests an opportunity to join the shared load, and the assertion is on the
  store load count rather than elapsed time. A fully deterministic barrier would require a test
  hook inside the singleflight implementation; the comment now states the trade-off honestly.
- **Major — reanalyze omitted `window.From`.** Not valid: the scorer's `buildWindow` writes both
  `From` and `To`, and the stored `window_info` for `erik` contains `from`/`to`; reanalyze uses
  the same scorer path.

### 2026-12-08 — Phase 5 CodeRabbit round (base `phase-4-complete`, 15 findings)

The first pass found 15 issues. Fixed: strict routes now fail closed when the limiter is missing
or the limit is non-positive, and a malformed `REDIS_URL` is a startup error; the worker keeps
its cache writer wired after a failed startup ping; read-through fills use `SetNX` so they cannot
overwrite a newer card; singleflight uses `DoChan` so a disconnected caller stops waiting; the
cooldown's `can_refresh_at` uses its acquired deadline; refresh bases "new data" on published
coverage (`data_through`/window end) instead of stored fact URLs, which also handles facts saved
by a job whose analysis insert failed; a transient `LatestAnalysis` error now returns `500`
instead of enqueueing blindly; the POST limiter runs inside CORS and the timeout so `429`s are
readable by browsers; `reanalyze` honours the previous card's exact `data_through` upper bound
and returns `ctx.Err()` on cancellation; merged reused/extracted facts are sorted before scoring;
the test suite gained nil-safe and barrier-based assertions. Config now validates positive cache,
stale, cooldown and rate-limit values. The calibration stub was verified: an empty `ListFacts`
only disables reuse, so calibration still extracts and scores every game. `endpoints.md` was
added at the user's request. `go test -race`, `go vet`, `golangci-lint` and `sqlc` drift are clean.

### 2026-12-07 — Phase 4 CodeRabbit round (base `phase-3-complete`, 0 findings)

The review covered the pipeline, worker, queue, handlers, calibration command, migration split and
the `backend/` -> `api/` restructure. No findings were reported; `go test -race`, `go vet`,
`golangci-lint`, `sqlc` drift and migration up/down were re-run clean after the move.

### 2026-12-06 — Phase 3 CodeRabbit round (base `phase-2-complete`, 16 findings)

All accepted and fixed; no disagreements or deferrals.

- **Major:** daily games were delimited by upstream metadata only, so a PGN tag could still feed
  day-scale clocks into time metrics -> the resolved `fact.TimeClass` is used. Comeback/blown-win
  eligibility and outcomes used different thresholds (`MaxDeficit`/`MaxAdvantage` vs stored flags)
  -> eligibility and outcome now both come from the current config. `time_trouble_rate` counted
  games with a starting clock but no measured ratio -> only games with a non-nil `MinClockRatio`
  count. The embedded config panicked during package init -> explicit initialiser with documented
  defaults and test validation.
- **Minor:** PGN `ECO` tags are now validated against the ECO pattern before use; an `ECOUrl`
  ending in the `openings` collection path is not treated as a name; OVR/MNT/conversion weights are
  bounded and normalised by their maximum to avoid float overflow; `NewScorer` deep-copies its
  input config; early parity must be measured at ply 20; insight tie-break is asserted
  lexicographically; out-of-session games, unknown metric names, session-gap overflow and both
  JSON encode errors are covered; the performance-rating clamp lives in `scoring.json`; feature
  version 3 is documented in the schema notes.

### 2026-12-05 — Phase 2 CodeRabbit round (base `phase-1-complete`, 4 findings)

- **Major:** malformed PGN such as `21` could panic inside the upstream scanner. `Parse` now
  recovers and returns an error; fuzz seeds and a regression test cover it.
- **Minor:** a leading blank line caused `headerTags` to return no tags, losing `Result`; header
  scanning now skips blank lines before the first tag. `Move.SAN` stored coordinate notation; it
  now uses `chess.AlgebraicNotation.Encode` so captures, castling and check suffixes are SAN.
  Fact thresholds were hard-coded; they now come from the embedded `scoring.json`, with
  zero-value fallback (completed as part of Phase 3). All fixed; no disagreements.

### 2026-12-05 — Phase 1 CodeRabbit round 2 (base 124d520, 12 findings)

All accepted and fixed; no disagreements or deferrals.

- **Major:** CI User-Agent was an unquoted YAML scalar containing `contact: ` (workflow could not
  load) -> quoted. Supplied `http.Client` values were not forced to return redirects before
  `Do` could follow them -> cloned with `CheckRedirect = ErrUseLastResponse`. A 429 cooldown was
  not shared, so another caller could send immediately -> shared not-before deadline checked
  before every attempt.
- **Minor:** `make build` now writes `bin/api` and `bin/worker`; User-Agent contact validation is
  shared by config and the client; 503 honours `Retry-After`; multiple clients share an injected
  `Limiter`; all player endpoints validate usernames before URL construction; `Retry-After` is
  never shortened (longer than `MaxRetryAfter` stops retrying and returns the full delay);
  routing 404/405 responses use the JSON envelope; contact values must parse as an email or a URL
  with a host; the error-envelope test now decodes the body.
- **Trivial:** staticcheck type declaration and test cleanup.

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
| `LLM_MODEL` | Gemini model | `gemini-3.5-flash-lite` |
| `LLM_BASE_URL` | Gemini REST root; HTTP is loopback-only | `https://generativelanguage.googleapis.com` |
| `LLM_DAILY_CAP` | Daily LLM request cap (`0` = unlimited) | `100` |
| `LLM_TIMEOUT` | Per-call LLM timeout | `60s` |
| `CORS_ORIGINS` | Allowed web origins | `http://localhost:3080` |
| `ANALYSIS_WINDOW_MONTHS` | Months considered | `12` |
| `ANALYSIS_MAX_GAMES` | Game cap | `3000` |
| `ANALYSIS_CACHE_TTL` | Redis analysis cache lifetime | `6h` |
| `ANALYSIS_STALE_AFTER` | Age before `stale: true` | `24h` |
| `REFRESH_COOLDOWN` | Per-player refresh cooldown | `1h` |
| `RATE_LIMIT_*` | Per-IP limits | defaults |
| `LOG_LEVEL` | slog level | `info` |

Never put real secrets in this file.

## BLOCKED: needs human

- None. Network access to Chess.com and the Gemini API works from this machine. A local
  `GEMINI_API_KEY` was used to verify `gemini-3.5-flash-lite` live (completion and streaming);
  without a key the product still serves template insights and disables chat with a friendly
  `503`.

## Known Issues / Tech Debt

- Phase 8 (hardening/demo) remains. The per-IP limiter keys
  on `RemoteAddr`; if a reverse proxy is added in front of the API, configure it to preserve
  client addresses or extend `clientIP` to trust a configured proxy header.
- The home page probes featured analyses directly; a missing card produces one expected 404 in
  the browser console before the UI hides it. A small `GET /players/featured` endpoint would
  remove the noise if the list grows.
- The attack axis reads low (often 33) for very strong blitz players because the calibration
  bounds for `aggression_index` sit above typical fast-chess values. This is a calibration
  judgement, not a frontend bug; revisit in Phase 8 with a larger, time-class-aware sample.
- A few earlier analyses stored `"insights": null` because a leftover development worker binary
  started before the insights wiring was polling the same Postgres. The API now fills a missing
  report with the deterministic summary on read; run only one worker per database and stop
  obsolete local binaries when using Compose.

## Open Questions

- Confirm Chess.com terms for a public portfolio site that caches and displays derived public
  data (attribution + not-affiliated notice included from day one).
- Confirm the contact address to embed in the production `CHESSCOM_USER_AGENT`.
- Confirm whether the demo should stay local or be hosted; hosting is deferred by the prompt.
- The prompt assumes ports 3000/8080; this machine has conflicts, so local Compose defaults to
  3080/8088. Confirm that is acceptable for the demo (the app remains 12-factor and can move to
  3000/8080 with Compose overrides).

## Changelog

- **2026-12-11 — Content pass, full engine docs and CI repair.** Matched the deterministic opener
  to the second-person style of the playstyle paragraph ("We analysed 81 of your bullet games and
  built this card with medium confidence."), removed the visible "Chess.com username" label above
  the search (the placeholder and screen-reader label remain), removed the heuristic line near the
  search and the duplicate confidence line on the card, and removed the "AI-generated, may be
  imperfect" badge from the scouting report. Evidence chips now read "Mate win share: 0.174";
  the sample size stays in the tooltip and the metrics table. The how-it-works coach copy now says
  "a coach who'll help you out", the footer asks "Want to know what each metric means?", and the
  About page documents the full engine: sample selection, fact extraction, every metric, axis
  weights and shrinkage, ATK/DEF/MNT/OVR formulas, tiers, archetypes, insight rules and the coach
  boundary. The card name plate now shows up to 20 characters without shrinking its font. On the
  CI side, bumped `govulncheck` to v1.11.0, pinned Go 1.26.12 and upgraded `go-redis` to v9.24.1 so
  the API job installs and its vulnerability scan passes.
  Why: the report should read in one voice, the engine should be explainable to a curious player,
  and the API job should fail on real defects rather than an obsolete toolchain.
- **2026-12-11 — Scouting-report polish and refresh pinning.** Removed the model/prompt footer and
  the old deterministic-disclaimer sentence, matched the two opening paragraphs to body size, and
  stopped the LLM or stored reports from repeating the confidence already stated by the summary.
  Fixed the refresh bug where a page without `time_class` in its URL could switch from the visible
  card to the automatic class: refresh and polling now pin the visible class. The time-class
  picker no longer shows snapshot counts, and search inputs no longer paint a focus ring on click.
  Why: the report should read as one clean statement, and refreshing a card must never change which
  time class the reader is looking at.
- **2026-12-10 — Phase 7 review fixes and time-class UX.** Closed the Phase 7 CodeRabbit
  findings (mobile-menu keyboard dismissal, stale compare responses, focus indicators, radar
  accessibility, reduced motion, coach scroll/IME handling, live-region placement, tier
  validation, duplicate card text, unmount aborts, stale refresh errors). Added
  Bullet/Blitz/Rapid/Daily selection on the player page with class-scoped analyze/refresh jobs,
  cache and cooldown keys; the deterministic scouting-report opener now names the sample and
  confidence in Go. Explained and repaired legacy null reports. Why: the card should let the
  player choose the pool they care about without any number losing its deterministic source.
- **2026-12-09 — Phase 7 frontend.** Shipped the full Next.js App Router experience against the
  real API: collectible player card with original SVG pieces and tier styling, accessible
  hand-rolled radar (single and compare, unavailable axes labelled `n/a`, hidden data table),
  evidence-linked scouting report, numbers table, as-of/refresh bar with cooldown, polling
  progress screen, streaming coach drawer with scoped starters, compare page with delta table,
  about page, 404/error boundaries, skeletons and toasts. Same-origin `/api/v1` via the Next
  rewrite; no browser CORS. Added the deferred footer attribution and heuristic disclaimer.
  Component tests cover the card, radar and coach streaming. Verified home, player (cached and
  cold), analysing, compare, coach and error states in a browser against live data.
  Why: the product promise is a card you can read at a glance and trust because every number is
  deterministic and every claim is attributable.
- **2026-12-09 — Phase 6 AI.** Added the Gemini REST client behind `llm.Client` (header auth,
  retries, SSE, blocked/empty/truncated errors), validated structured insights with deterministic
  template fallback and material-change reuse, a shared Redis daily cap, and SSE coach chat with
  scoped untrusted player context, per-IP/per-player limits, heartbeats, deadline reporting and
  graceful no-key behaviour. Numeric claims in generated prose are checked against the analysis.
  Verified live with `gemini-3.5-flash-lite`; review fixes applied. Why: the card's prose and chat
  must describe the deterministic numbers without inventing or leaking instructions.
- **2026-12-05 — Phase 0 foundations.** Go module, validated env config, slog, stdlib router with
  request ID/recovery/access log/CORS/security headers, health and readiness, embedded goose
  migration, SQLC schema/queries/store, Compose (postgres, redis, api, worker, web), multi-stage
  images, Next.js shell with bundled OFL fonts and the wooden-board design tokens, Makefile,
  golangci config, CodeRabbit config, GitHub Actions, README. Why: a tested, runnable base so
  later phases only add domain code.
- **2026-12-05 — Phase 2 PGN and facts.** Selected `corentings/chess/v2` (MIT) after checking
  replay, FEN, command comments and real Chess.com PGNs. Added `pgn.Parse` with per-move
  captures/checks/castling/mate, material snapshots, queen/non-pawn endgame markers and tolerant
  `[%clk]` parsing; added `analysis.ExtractFact` for the compact fact contract, a real-game golden,
  fuzz targets and benchmarks. Why: facts are the only per-game data kept, so they must be
  correct, deterministic and cheap to recompute into scores.
- **2026-12-05 — Phase 1 review fixes.** Shared contact validation; shared process limiter;
  Retry-After honoured on 429 and 503, never shortened, and held as a client cooldown; supplied
  HTTP clients forced not to follow redirects; usernames validated before every player endpoint;
  JSON error envelopes for routing 404/405; CI User-Agent quoted; `make build` writes binaries.
- **2026-12-05 — Phase 1 PubAPI client.** Added typed lenient models, serial size-1 limiter,
  conditional GET with ETag/Last-Modified, 301-once same-host redirects, 404/410/429 semantics,
  Retry-After and exponential backoff with jitter, context cancellation, username validation and
  PathEscape, discovery helpers, Postgres cache adapter, `cmd/probe`, real-shaped fixtures and
  httptest coverage. Why: every downstream number depends on polite, correct ingestion.
- **2026-12-05 — Phase 0 review fixes.** Addressed all 16 CodeRabbit findings (Next.js advisory,
  Docker architecture, per-player game uniqueness, nested transactions, job ownership, loopback
  ports, build-time web proxy, SQLC drift, context/UA validation, rune limits). Why: close the
  security and data-integrity gaps before building on the foundation.
- **2026-12-05 — Project context created.** Captured architecture, decisions, API quirks,
  data model, scoring and AI plans before writing code.
