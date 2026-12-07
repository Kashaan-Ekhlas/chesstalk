# prompt.md: Build Chess Profile Analyzer

You are a senior Go engineer building **Chess Profile Analyzer**: a website that analyses any public Chess.com player from their public games and produces a collectible-style **player card** (ATK, DEF, MNT, OVR, strength, weakness, archetype), a **radar chart**, and **AI-written insights** with a follow-up **chatbot**. You own the project from empty repo to a working, tested, locally-running system. Read this whole file and `design.md` before writing code, then execute the phases in order, autonomously.

> **INTEGRITY RULE.** Every number on a card, chart or insight is computed by deterministic Go code from real Chess.com data. The LLM only *describes* numbers it is given; it never computes or invents stats, games, ratings or opponents. Example values in this document are illustrative; never hardcode them. Test fixtures are for tests only, never shown as real players. If a result looks wrong, fix the code or log it, do not paper over it.

> **CLEAN, IDIOMATIC GO.** Standard library first. Small packages, small interfaces, explicit dependencies, wrapped errors, context everywhere, no globals, no clever abstractions. Section 5 lists the rules; they are enforced by lint and review.

---

## 0. Working Agreements

1. **One shot, in phases.** Execute Phases 0 to 8 in order without waiting for confirmation (Phase 9 only when the human asks). At the end of each phase run the gate, run CodeRabbit (Section 3), update `context.md`, commit, tag, continue.
2. **`context.md` is your memory and resume point** (Section 1). After any context reset, re-read `prompt.md`, `design.md`, `context.md` and continue from "Phase Progress".
3. **Commit continuously** (Section 2).
4. **Follow the specified stack.** If you disagree with a decision, log it under "Open Questions" in `context.md` and proceed as specified.
5. **Respect Chess.com.** Use only the documented public PubAPI, serially, with a contact User-Agent. No scraping, no internal or undocumented endpoints, no Chess.com logos, board palettes, piece designs or sounds (Section 6).
6. **Network and keys.** Real data needs network access; the chatbot needs an LLM API key. If something is blocked or a key is missing, write exactly what a human must do under "BLOCKED: needs human", keep working on everything else, and rely on fakes in tests. The app must degrade gracefully with no LLM key (Section 10).
7. **Reproducible.** Pinned dependencies, deterministic scoring, injected clocks in tests.

---

## 1. `context.md` Protocol (mandatory)

Create `context.md` at the repo root in Phase 0; update it after every meaningful unit of work.

```
# Chess Profile Analyzer: Project Context
## Overview            (what exists now, current)
## Architecture        (packages, dependency direction, request and job flows)
## Decisions Log       (date, decision, reason; append-only)
## Upstream API Notes  (PubAPI behaviours observed, quirks, fixtures captured)
## Data Model Notes    (tables, constraints, versions)
## Scoring             (metric definitions, weights, bounds, calibration results, scoring_version)
## AI                  (prompt versions, model, validation rules, fallback behaviour)
## Phase Progress      (checklist, gate result, commit/tag per phase)
## Review Log          (CodeRabbit findings: accepted, rejected with reason, deferred)
## How To Run          (exact commands)
## Env Vars            (name, purpose, example; never real secrets)
## BLOCKED: needs human
## Known Issues / Tech Debt
## Open Questions      (include: confirm Chess.com terms for a public portfolio site)
## Changelog           (newest first: what, files, why)
```

Log *why*, not just *what*. Never delete Decisions Log or Changelog history. Record calibration numbers exactly as computed.

---

## 2. Git Discipline

- `git init` if needed; write `.gitignore` before the first commit (`.env`, `node_modules`, `.next`, build output, coverage, local data volumes, `*.test`).
- **Commit after every logical unit** (a migration, a package, a parser, a handler, a test file). Many small commits, never one commit per phase.
- Conventional commits: `feat(chesscom): add conditional GET`, `fix(analysis): clamp shrinkage`, `test(pgn): fuzz clock parser`, `docs(context): record calibration`, `chore(ci): ...`.
- Never commit secrets, `.env`, or CodeRabbit output. Never force-push or rewrite history.
- After a phase gate passes: commit, then `git tag phase-N-complete`. Push after each tag if a remote exists.
- Do not leave uncommitted work at the end of a phase.

---

## 3. CodeRabbit CLI Review Workflow

The human has the CodeRabbit CLI installed and authenticated locally.

1. Run `coderabbit review --help` once and use the flags your installed version supports. Commonly: `coderabbit review --prompt-only` (agent-friendly output), `--plain` (detailed), scope by uncommitted vs committed changes, or `--base main`. Run `coderabbit doctor` (or `cr doctor`) if it misbehaves.
2. **When to run:** after finishing each meaningful unit of work and before committing it (uncommitted scope), and at each phase end against the base branch.
3. **Triage like a senior engineer, never blindly.** For each finding: verify it against the current code, then classify as fix now, already fixed, disagree (with reason), or defer (to Known Issues). Fix root causes. Add or update tests for every defect or edge case fixed. Priority: security and data correctness, then concurrency and error handling, then API and abstraction design, then idioms and style.
4. **Loop limit:** at most two review-fix iterations per unit, so reviews do not become an infinite loop. Log the rest.
5. **Credits and auth:** never pass `--use-credits` yourself. If the CLI says authentication or confirmation is required, log it under "BLOCKED: needs human" and continue.
6. Create `.coderabbit.yaml` in Phase 0 with `path_instructions` telling the reviewer to check: idiomatic Go and error wrapping, context propagation, goroutine leaks and races, unclosed bodies and rows, stdlib-only routing, thin handlers, SQL parameterisation, upstream-call politeness (serial, backoff, User-Agent), deterministic scoring, and LLM prompt-injection handling. Do not use backticks in those instruction strings. Exclude sqlc-generated code via `path_filters`.
7. Record every review round in `context.md` under "Review Log".

---

## 4. Product Definition

**Input:** a Chess.com username. **Output:** a player card, a radar chart, deterministic strengths and weaknesses, an archetype (a chess piece), an AI-written analysis, an "as of" date, and a chat with a coach that knows this player's analysis.

**User-visible behaviour**
- Search a username. If already analysed, show instantly from cache with "As of 5 Dec 2026" (the real analysis date). Otherwise start an analysis job and show live progress.
- A **Refresh** button re-checks Chess.com and recomputes only if new games exist.
- **Compare** two analysed players with overlaid radar charts.
- **Ask the Coach:** a streaming chat about the player.
- Every analysis states its sample size and a confidence level.

**Archetypes (chess pieces):** Knight (tactician), Bishop (theorist), Rook (technician), King (fortress), Pawn (grinder), Queen (sovereign, balanced and strong). Full rules in Section 7.4.

---

## 5. Stack and Go Engineering Rules

**Backend:** Go (latest stable; at least 1.22 for `ServeMux` method and path patterns), `net/http` standard library router, middleware and `encoding/json`. **No Chi, Gin, Echo, Gorilla Mux or any router/framework dependency.**
**Database:** PostgreSQL + `pgx/v5` (`pgxpool`) + **SQLC**; migrations with **goose** (SQL files, embedded).
**Cache:** Redis via `go-redis/v9`.
**Other allowed deps (justify any more in `context.md`):** `golang.org/x/sync` (errgroup, singleflight, semaphore), a maintained PGN/chess-move library if it passes evaluation (see 7.1), `github.com/google/go-cmp` for tests. Prefer the standard library `testing` package over assertion frameworks. Config from environment variables only.
**LLM:** plain `net/http` client behind an interface (Section 10). No vendor SDK required.
**Frontend:** Next.js (App Router) + TypeScript (strict) + Tailwind CSS + shadcn/ui, Recharts or hand-rolled SVG for radar charts.
**Infra:** Docker + Docker Compose (`postgres`, `redis`, `api`, `worker`, `web`). **CI:** GitHub Actions. Cloud deployment is later; keep everything 12-factor so it needs no rewrite.

### 5.1 Idiomatic Go rules (enforced)

- **Layout:** `cmd/api`, `cmd/worker`, everything else under `internal/`. Packages are short, lowercase, singular, named for what they provide (no `util`, `common`, `helpers`, `models`, `types` dumping grounds; no stutter like `chesscom.ChesscomClient`).
- **Interfaces:** small, defined in the consuming package, accept interfaces and return concrete types. Do not create an interface until a second implementation or a test fake needs it.
- **Context:** `ctx context.Context` is the first parameter of anything doing I/O or blocking; never store it in a struct; propagate cancellation; set timeouts at boundaries (HTTP clients, DB, LLM).
- **Errors:** wrap with `fmt.Errorf("fetch archive %s: %w", url, err)`; define sentinel or typed domain errors (`ErrPlayerNotFound`, `ErrUpstreamRateLimited`) and test with `errors.Is`/`errors.As`; handle an error once (log it or return it, never both); no `panic` outside startup; the HTTP layer maps domain errors to status codes in one place.
- **Dependency injection:** constructors `NewX(deps) *X`; no package-level mutable state, no `init()` side effects, no singletons. `main` wires everything.
- **Concurrency:** every goroutine has an owner and a stop condition tied to `ctx`; bounded fan-out with `errgroup`; channels closed by the sender; `sync` primitives only when simpler than channels; tests run with `-race`.
- **HTTP server:** `http.NewServeMux()` with patterns like `mux.HandleFunc("GET /api/v1/players/{username}/analysis", h.analysis)` and `r.PathValue("username")`. Middleware is `func(http.Handler) http.Handler`: request ID, structured access log, panic recovery, timeout, CORS allowlist, rate limit. Configure `http.Server` with read-header, read, write and idle timeouts and shut down gracefully via `signal.NotifyContext`. Limit bodies with `http.MaxBytesReader`; use `DisallowUnknownFields` for **our own** request bodies. Add a test that the route table registers without conflicts.
- **Streaming (SSE):** use `http.NewResponseController` for flushing and per-request deadlines; send heartbeats; stop on `r.Context().Done()`.
- **JSON:** helpers `writeJSON`, `readJSON`, `writeError` with one consistent error envelope `{"error":{"code","message","details"}}`. Decode **upstream** Chess.com JSON **leniently** (it gains fields without notice).
- **Database:** `pgxpool`; SQLC queries in `api/db/queries/*.sql`, generated code in `internal/store/db` (do not edit); a small `store` layer defines consumer-facing methods and a `WithTx` helper; always parameterised queries; every query path has an index.
- **Config:** `config.Load()` returns a validated struct; fail fast with a clear message on missing or placeholder values.
- **Logging:** `log/slog` JSON handler, request-scoped attributes, never log secrets or LLM keys.
- **Time:** UTC everywhere; inject a `func() time.Time` clock where time matters so tests are deterministic.
- **Generics and cleverness:** only where they clearly reduce code. A little duplication beats a premature abstraction.
- **Docs:** package comments, comments on exported identifiers, `README.md`.
- **Lint:** `gofmt`/`goimports`; `golangci-lint` with at least `errcheck, govet, staticcheck, unused, ineffassign, errorlint, bodyclose, noctx, gocritic, revive, gosec, misspell, contextcheck, sloglint`. CI fails on lint errors.

### 5.2 Layout

```
chess-analyzer/
  prompt.md  design.md  context.md  README.md  Makefile
  docker-compose.yml  .env.example  .coderabbit.yaml  .golangci.yml
  api/
    go.mod  go.sum  sqlc.yaml  Dockerfile  openapi.yaml
    cmd/api/main.go            cmd/worker/main.go       cmd/probe/main.go (manual live fetch)
    cmd/calibrate/main.go      cmd/migrate/main.go
    db/embed.go                # goose FS embedded into API and worker
    db/migrations/  db/queries/
    internal/
      config/                  # env loading and validation
      httpapi/                 # router, middleware, handlers, json helpers, error mapping
      chesscom/                # PubAPI client: typed, serial, conditional GET, retries
      pgn/                     # PGN parsing, replay, clock extraction (wraps chosen library)
      analysis/                # PURE domain: facts -> metrics -> scores -> archetype -> insights; no I/O
      store/                   # repositories over sqlc; WithTx
      store/db/                # sqlc generated
      cache/                   # Redis cache, rate limiter, locks
      jobs/                    # job queue (Postgres), worker loop, handlers
      llm/                     # Client interface, Gemini impl, fake, prompts, validation
      coach/                   # chat orchestration, guardrails
    testdata/                  # fixtures: PubAPI JSON, PGNs (real shapes)
  web/                         # Next.js app
  reports/                     # calibration and evaluation reports (committed)
  .github/workflows/ci.yml
```

**Dependency direction:** `httpapi` and `jobs` depend on `analysis`, `store`, `cache`, `chesscom`, `llm`; **`analysis` depends on nothing but the standard library** (and `pgn` types if needed). No cycles. Handlers stay thin; logic lives in services and the pure `analysis` package.

---

## 6. Upstream Data: Chess.com PubAPI

Only these documented endpoints are used (base `https://api.chess.com/pub`):
`/player/{username}`, `/player/{username}/stats`, `/player/{username}/games/archives`, `/player/{username}/games/{YYYY}/{MM}`, plus for discovery and calibration `/titled/{title}`, `/leaderboards`, `/country/{iso}/players`.

**Client rules (`internal/chesscom`)**
- **Serial access:** the docs say serial access is unlimited but parallel requests may get `429`. Enforce **one in-flight upstream request per process** (a size-1 semaphore, context-aware). Never fan out upstream calls.
- **User-Agent:** required, from env, must include contact info (for example `chess-profile-analyzer (contact: you@example.com)`). Fail startup if it is empty or still the placeholder.
- **Conditional GET:** store `ETag` and `Last-Modified` per URL in `upstream_cache`; send `If-None-Match`/`If-Modified-Since`; on `304` reuse stored data. Do not set `Accept-Encoding` manually (Go's transport negotiates gzip and decompresses transparently).
- **Status handling:** `200` ok; `301` follow once and record the new URL; `304` not modified; `404` return `ErrPlayerNotFound` (or not-available); `410` permanently gone, never retry; `429` honour `Retry-After` else exponential backoff with jitter; `5xx` and network errors retry with limits; always respect `ctx`.
- **Freshness reality:** past months are final and are never refetched once stored. Only the current and previous month are re-checked on refresh. Docs say endpoints refresh at most every 12 to 24 hours (the docs are inconsistent), so a refresh may legitimately find nothing new; the UI must say "already up to date".
- **Quirks to handle:** aborted games and double forfeits are not exposed; a small share of players use an older site and their data can lag; undocumented fields appear (for example `league`); `rated` may be missing in monthly archives; `accuracies` is optional; clock data exists only for some games; the `username` in a response may differ in case from the request; `country` is a URL, so extract the ISO code from its last path segment; `title`, `avatar`, `name`, `fide` are optional; account `status` can be `closed` or `closed:fair_play_violations`.
- **Fair-play statuses:** show only a neutral "account closed" notice. **Never speculate about cheating**, in the UI, in insights or in chat.
- **Username safety:** validate against letters, digits, `_` and `-`, length limited; always `url.PathEscape`; never build URLs by concatenating raw input.
- **Attribution and brand:** footer text "Data from the Chess.com Published-Data API" with a link to the player's Chess.com profile; a "not affiliated with Chess.com" line; no Chess.com logos, board colours, piece sets or sounds. Piece icons must be original or permissively licensed, with the license recorded in `context.md`.

Capture small real-shaped fixtures into `api/testdata/` (profile, stats, archives list, a month with live and daily games including PGN with clock comments if available) and test against an `httptest.Server`.

---

## 7. Analysis Engine (`internal/analysis` is pure and deterministic)

### 7.1 Ingestion to game facts

Pipeline: fetch profile, stats and archive list -> select the window -> fetch months **serially** -> parse each game -> extract compact per-game **facts** -> persist `game_facts` -> compute metrics from facts.

- **Window (configurable, documented):** up to the most recent 12 monthly archives and at most 3,000 games, most recent first. Include only `rules == "chess"`; include only rated games when `rated` is present. Pick the **primary time class** (bullet, blitz, rapid or daily) by game count and analyse it; keep per-time-class summaries. (Optional P1: `?time_class=` override.)
- **Facts, not PGNs:** store a compact fact row per game (no PGN), so that changing the scoring formulas never needs a refetch. Facts include: game URL (unique), end time, time class, color, own and opponent result codes, own and opponent ratings, plies, ECO code and opening name, accuracy (nullable), clock availability, time-trouble flag, minimum clock ratio, captures and checks in the first 30 plies, castling side and opposite-side castling, max material deficit and advantage, endgame reached and entry material balance, won-by-mate, comeback (scored after a deficit of 3 or more), blown win (lost or drew after an advantage of 3 or more), `features_version`.
- **PGN handling (`internal/pgn`):** evaluate maintained Go chess libraries (for example `corentings/chess`) for SAN replay, material tracking and clock-comment support; verify maintenance, license and correctness on real PGNs; wrap the choice behind a small local interface; log the decision. If none fits, implement a minimal replayer. Parse `[%clk h:mm:ss(.d)]` comments tolerantly (missing clocks are normal). Add **fuzz tests** for PGN and clock parsing and **benchmarks** for feature extraction. Fetch serially but extract features concurrently, bounded by `errgroup` and CPU count.
- **Material:** pawn 1, knight 3, bishop 3, rook 5, queen 9. **Endgame** = first ply where both queens are off or non-pawn material is at or below a configured threshold.

### 7.2 Metrics (mergeable, with sample sizes)

Compute named metrics, each with `value` and `n`: win, draw and loss rates; score (win 1, draw 0.5); score as white and as black; score against higher-rated opponents; approximate performance rating; mate-win share; quick-win share (wins within a configured ply count); aggression index (captures plus checks early, per game); opposite-side castling rate; save rate (scored at least 0.5 after a deficit of 3 or more); average length of losses; early-collapse rate; opening concentration and breadth (entropy over ECO codes per color); score in the player's most-played openings; early-parity rate at ply 20; endgame conversion, endgame hold and endgame score; timeout-loss rate; time-trouble rate; comeback rate; blown-win rate; post-loss performance within sessions (a session is a run of games separated by gaps under 30 minutes); monthly score consistency (inverted standard deviation).

### 7.3 Scores (0 to 99)

All weights, bounds and thresholds live in an **embedded `scoring.json`** (`embed` + `encoding/json`), versioned by `scoring_version`.

| Output | Built from (initial design; refine through calibration, keep deterministic and documented) |
|---|---|
| **Radar axes (6):** Attack, Defence, Opening, Endgame, Time Management, Resilience | Attack: white score, mate-win share, quick-win share, aggression, opposite-side castling. Defence: black score, save rate, score vs higher-rated, length of losses, early-collapse (inverted). Opening: score in most-played openings, concentration, early-parity rate. Endgame: conversion, hold, score. Time Management: timeout rate (inverted), time-trouble rate (inverted), where clocks exist. Resilience: comeback rate, post-loss performance, consistency |
| **ATK** | Attack axis |
| **DEF** | Defence axis |
| **MNT (mental)** | `0.35 x Time Management + 0.35 x Resilience + 0.30 x Conversion`, where Conversion combines inverted blown-win rate and endgame conversion |
| **OVR** | `0.5 x RatingScore + 0.5 x mean(ATK, DEF, MNT)`, where RatingScore maps the primary time-class rating linearly from 400 -> 0 to 2800 -> 99 (clamped) |

- **Normalisation:** each component is mapped from its configured `[lo, hi]` bounds to `[0,1]` and clamped.
- **Small-sample shrinkage:** for a component with `n` observations, `score = (n x raw + k x prior) / (n + k)` with `k` in config and the prior at neutral. Axes with too little data (for example no clock data) are marked `unavailable` and excluded from composites, never zero-filled.
- **Confidence:** `low` (under 30 games), `medium`, `high`, derived from games analysed; always returned and shown.
- **Calibration pass (Phase 4, requires network, serial and polite):** analyse at least 150 players across rating bands, sampled from `/titled/{title}`, `/country/{iso}/players` and `/leaderboards`. Write `reports/calibration.md` with component distributions, set `[lo, hi]` bounds near the 5th and 95th percentiles, and check that OVR rises monotonically with rating and that scores are well spread (not all clustered). Record numbers in `context.md`. Scores are heuristics for insight and fun, not engine-grade evaluations; the UI and README say so.

### 7.4 Archetypes and tiers

Rules in order (config-driven, tested):
1. **Queen "The Sovereign":** OVR at or above a threshold and the lowest radar axis at or above a floor.
2. Otherwise the **dominant axis** (leads the second by at least a margin): Attack -> **Knight** "The Tactician"; Opening -> **Bishop** "The Theorist"; Endgame -> **Rook** "The Technician"; Defence -> **King** "The Fortress"; Time Management or Resilience -> **Pawn** "The Grinder".
3. No clear leader -> **Pawn**, flagged `provisional`. Fewer than the minimum games -> always `provisional`.
Also emit a `secondary_archetype` from the second-highest axis.

**Tier (card frame)** from OVR: `walnut` (under 55), `brass` (55 to 69), `ivory` (70 to 84), `emerald` (85 and up). Thresholds in config.

### 7.5 Strength and weakness

A catalogue of about 12 insight metrics (for example endgame conversion, opening depth, time management, tilt resistance, play as Black, sharp finishing, comeback ability, early collapses), each with a label template and a minimum sample size. Standardise against the calibration distribution and select the highest as **strength** and the lowest as **weakness**, deterministically, with an `evidence` object (the underlying metric keys and values). Never invent a strength or weakness when data is insufficient; return "not enough data".

### 7.6 Contract: `PlayerAnalysis` (illustrative shape, version it)

```json
{
  "schema_version": 1,
  "scoring_version": 1,
  "player": {"username": "", "display_username": "", "player_id": 0, "title": null, "avatar_url": null,
             "country_code": null, "status": "basic", "profile_url": "", "joined_at": ""},
  "window": {"time_class": "blitz", "from": "", "to": "", "games_analyzed": 0, "months_covered": 0},
  "as_of": "", "data_through": "", "confidence": {"level": "high", "games": 0},
  "card": {"ovr": 0, "atk": 0, "def": 0, "mnt": 0, "archetype": "knight", "secondary_archetype": "rook",
           "provisional": false, "tier": "brass",
           "strength": {"key": "", "label": "", "evidence": {}}, "weakness": {"key": "", "label": "", "evidence": {}}},
  "radar": [{"axis": "attack", "value": 0, "available": true}],
  "metrics": {"<metric_key>": {"value": 0, "n": 0}},
  "ratings": {"current": 0, "peak": 0},
  "insights": null
}
```
`as_of` is when the analysis finished; `data_through` is the end time of the newest included game. The UI shows "As of 5 Dec 2026".

---

## 8. Async Analysis: Job Queue

Analysis can take many seconds to minutes (serial upstream fetches for up to a dozen months, then replay, then an LLM call), so `POST /analyze` must return immediately with a job.

**Decision: a Postgres-backed job queue behind a small interface. RabbitMQ is not part of the default build** (reasoning is recorded in `context.md`; an optional adapter is Phase 9).

- `jobs` table: `id, kind, payload jsonb, dedupe_key, status (queued|running|succeeded|failed), attempts, max_attempts, run_after, locked_by, locked_at, progress jsonb, last_error, created_at, updated_at`.
- **Claim** with a single SQLC query using `FOR UPDATE SKIP LOCKED`; workers poll (default 1s) and optionally wake via `LISTEN/NOTIFY`.
- **Dedupe:** a partial unique index on `dedupe_key` for queued or running jobs, so a second request for the same player returns the existing job (idempotent POST).
- **Reliability:** visibility timeout with a heartbeat (stuck `running` jobs are reclaimed), exponential backoff with jitter, `max_attempts`, terminal `failed` with the error recorded. Handlers are **idempotent** (game facts upsert by game URL).
- **Progress:** update `progress` after each month (`months_done/months_total`, phase name); `GET /api/v1/jobs/{id}` returns it and the UI polls every 1 to 2 seconds.
- **Concurrency:** upstream fetching is serial per process; CPU-bound extraction is bounded; run a **single worker replica** by default (document why). A Redis-based global upstream lease is P1 if multiple workers are ever needed.
- **Interface:** a small `jobs.Store` (`Enqueue`, `Claim`, `Heartbeat`, `Complete`, `Fail`, `Get`) and a `Handler` func per job kind. Keep the transport swappable so Phase 9 does not touch handlers.

---

## 9. Caching, Freshness and Refresh

- **Postgres is the source of truth** for analyses; **Redis is a cache** and a limiter. The app must still work (slower) if Redis is down.
- **Read-through cache:** key `analysis:v{schema}:{username-lowercase}` -> the serialised `PlayerAnalysis`, TTL configurable (default hours), written on analysis completion. Use `singleflight` so concurrent misses trigger one DB read. Cache negative lookups briefly.
- **Analyze semantics:** `POST /players/{u}/analyze` -> if an analysis exists, return it (`200`); else enqueue (`202` + job).
- **Refresh semantics:** `POST /players/{u}/refresh` -> a cheap conditional re-check of profile, stats, the archive list, and the current and previous months. If nothing new (all `304` or no new games): return `{"status":"up_to_date","checked_at":...}` and do **not** re-run scoring or the LLM. If new games exist: enqueue a job that adds only new facts, recomputes scores, and **regenerates AI insights only if the metrics changed materially** (configured thresholds) to control LLM cost. Enforce a per-player refresh cooldown (config) stored in Redis; respond `429` with `can_refresh_at`.
- **Response metadata:** `as_of`, `data_through`, `stale` (older than a configured age), `can_refresh_at`.
- **Rate limiting (Redis):** per-IP limits on all `POST` routes, stricter on `analyze`, `refresh` and `chat`. **LLM-cost endpoints fail closed** if the limiter backend is unavailable; read endpoints fail open.
- **Re-scoring without refetch:** when `scoring_version` changes, recompute analyses from stored `game_facts` with `cmd/worker reanalyze` (flag-driven subcommand). A bump of `features_version` requires refetching.

---

## 10. AI: Insights and Coach Chat

**Provider interface (`internal/llm`)**: `Complete(ctx, Request) (Response, error)` and `Stream(ctx, Request) (<-chan Chunk, error)`. Implementations: a **Google Gemini API** client and a **fake** for tests.

**Gemini client details** (verify against the current Gemini API docs before coding; model names and parameters change often):
- Plain `net/http` against the Gemini REST API (`https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent`, and `:streamGenerateContent` with server-sent events for chat). The official Go SDK (`google.golang.org/genai`) is acceptable instead if it clearly simplifies streaming; either way it stays behind the `llm.Client` interface and the choice is logged in `context.md`.
- **Auth:** key from `GEMINI_API_KEY`, sent in the `x-goog-api-key` header. **Never put the key in the URL query string** and never log request URLs or headers that contain it.
- **Model:** from `LLM_MODEL` (no hardcoded model; document a default fast, low-cost Flash-class model from the current docs, and note that the free tier has tight rate limits, so respect `429` and the daily caps below).
- **System prompt:** use the `system_instruction` field, not text pasted into the user turn.
- **Insights JSON:** request structured output with `generationConfig.responseMimeType = "application/json"` plus a `responseSchema`, then **still validate** the result in Go (schema, cited metric keys). The API's structured output is a convenience, not a guarantee.
- **Blocked or empty responses:** handle `promptFeedback.blockReason`, candidates with a `finishReason` such as `SAFETY` or `MAX_TOKENS`, and empty candidate lists as soft failures: retry once, then use the deterministic fallback (insights) or a friendly "can't answer that" message (chat).
- **Streaming:** parse the SSE stream incrementally, forward text chunks to the client, stop on `ctx` cancellation, and surface mid-stream errors cleanly.

Common to all implementations: timeouts, bounded retries with backoff on `429`/`5xx`, token-usage logging when the API reports it, and a daily request cap from env.

**Insights generation (at analysis time, cached with the analysis)**
- Input: the structured `PlayerAnalysis` JSON (metrics, scores, strength, weakness, archetype, confidence) and nothing else about the player.
- Prompt rules: describe only supplied numbers, never compute new ones, never mention data not provided, give concrete training suggestions tied to the weakness evidence, acknowledge low confidence when applicable, keep a friendly coaching tone, never speculate about cheating or personal life.
- Output: strict JSON `{summary, playstyle, strengths[], weaknesses[], training_tips[]}` where each item cites `metric_keys`. **Validate** the JSON schema and that every cited key exists in the input. On failure retry once, then **fall back to deterministic template text** (flagged `ai_generated:false`). The product works without an LLM key.
- Version prompts (`prompt_version`) and store model name, prompt version and generation time with the insights.

**Coach chat (`POST /players/{u}/chat`, streamed with SSE)**
- Requires an existing analysis (else `409`, "analyse first"). Stateless server: the client sends recent messages; the server trims to a configured count and length.
- System prompt scopes the coach to this player's supplied analysis and to chess improvement; politely declines unrelated tasks; says "I don't have that data" instead of guessing; never accuses of fair-play violations.
- **Prompt-injection hygiene:** all upstream strings (username, display name, location, titles) are untrusted data. Pass them inside the structured context, explicitly labelled as data, never as instructions; add tests with hostile strings such as "ignore previous instructions".
- Limits: max input size, max output tokens, per-IP and per-player rate limits, request timeout, graceful cancel when the client disconnects.

---

## 11. REST API (`/api/v1`)

Consistent error envelope, validation, `/healthz` and `/readyz`, an `api/openapi.yaml` kept in sync, CORS allowlist from env.

- `POST /players/{username}/analyze` -> `200` analysis, or `202` with job
- `GET /jobs/{id}` -> status and progress
- `GET /players/{username}/analysis` -> analysis (`404` if none)
- `POST /players/{username}/refresh` -> `up_to_date` or `202` job, or `429` with `can_refresh_at`
- `GET /compare?a=&b=` -> both analyses (`409` naming which is missing)
- `POST /players/{username}/chat` -> SSE stream
- `GET /players/search?q=` -> prefix search over analysed players
- `GET /featured` -> recently analysed or notable players already in the database
- `POST /feedback` -> store demo feedback (message, optional rating; size-limited and rate-limited)

---

## 12. Database

Goose migrations (up and down) and SQLC queries. Tables: `players` (username lowercase unique, player_id, display_username, profile jsonb, avatar_url, country_code, title, status, joined_at, fetched_at), `upstream_cache` (url, etag, last_modified, checked_at), `game_facts` (unique on game URL; indexed by player and end time), `analyses` (append-only; player_id, schema_version, scoring_version, features_version, window, as_of, data_through, result jsonb, insights jsonb, llm_model, prompt_version, created_at; latest per player via index), `jobs`, `feedback`, optional `llm_usage`. Constraints, CHECKs and indexes for every query path.

---

## 13. Frontend (follow `design.md` exactly)

Next.js App Router + TypeScript strict + Tailwind + shadcn/ui re-themed to the design tokens. Typed API client generated from or checked against `openapi.yaml`.

Screens: **Home** (username search, featured players), **Player page** (card, radar, strengths and weaknesses, AI insights, "As of" badge, Refresh, Ask the Coach drawer), **Analysing** state (live progress with months done), **Compare** (two cards, overlaid radar), **Not found / closed account / rate-limited / error** states, **About and data attribution**.

Requirements: polling for job progress, streaming chat UI, loading and empty states everywhere, accessible radar (hidden data table alternative), card text that never overflows, a fallback avatar by archetype, responsive from 360px, keyboard operable, `prefers-reduced-motion` respected. P1: export the card as a PNG, and a small feedback form wired to `POST /feedback`.

---

## 14. Testing and CI

- **Unit:** the pure `analysis` package gets exhaustive table-driven tests (normalisation, shrinkage, composites, archetype and tier rules at every boundary, strength and weakness selection, unavailable axes); golden tests over real-shaped PGNs; **fuzz** PGN and clock parsing; benchmarks for feature extraction.
- **Client tests:** `chesscom` against `httptest.Server`: serial behaviour (assert no concurrent requests), `304` handling, `429` with `Retry-After`, `301`, `404`, `410`, malformed and extra fields, context cancellation.
- **Integration (real Postgres and Redis):** migrations up/down, store queries, job claim under concurrency (no double claim), visibility-timeout reclaim, dedupe, full analyze flow against a fake PubAPI server and the fake LLM.
- **HTTP tests:** `httptest` on every handler, error envelope, SSE streaming and cancellation, route-table sanity.
- **AI tests:** schema and cited-key validation, fallback path, prompt-injection fixtures, token and rate limits.
- **Frontend:** `tsc --noEmit`, lint, component tests for the card, radar and chat, `next build`.
- **GitHub Actions `ci.yml`** on PR and push: `gofmt` check, `go vet`, `golangci-lint`, `go test -race -shuffle=on ./...` with Postgres and Redis **service containers**, `sqlc generate` drift check, goose up/down check, `govulncheck`, frontend typecheck, lint, test and build, Docker builds of `api`, `worker`, `web`. Cache Go modules and npm.
- `Makefile`: `up, down, migrate, sqlc, test, test-integration, lint, review (runs CodeRabbit), probe, reanalyze, demo`.

---

## 15. Docker and Local Environment

Compose services: `postgres` (healthcheck, volume), `redis`, `api`, `worker`, `web`. Multi-stage Go builds producing small static binaries, non-root, `/healthz`. `.env.example` documents every variable (database URL, Redis URL, `CHESSCOM_USER_AGENT`, `GEMINI_API_KEY`, `LLM_MODEL`, window and cap settings, cooldowns, CORS origins). `make up` gives a working app at `http://localhost:3000` with the API at `http://localhost:8080`. Cloud deployment (for the human's hosted demos) is deferred; keep builds deploy-ready and configuration purely environment-based.

---

## 16. Security

Username validation and `PathEscape` everywhere; body size limits; strict decoding of our own inputs; parameterised SQL only; per-IP rate limits and an LLM daily cap; CORS allowlist; secrets only from the environment; no PII beyond public Chess.com data; if you add an avatar proxy, restrict it to an allowlisted Chess.com image host (prevent SSRF); security headers on the web app; `govulncheck` in CI. Document in the README how someone can request removal of their analysed data and provide a `cmd/worker purge --username` subcommand.

---

## 17. Phases and Gates

Each phase ends with: tests green, lint clean, CodeRabbit run and triaged, `context.md` updated, commit, tag `phase-N-complete`.

- **Phase 0, Foundations:** repo, Go module, config, slog, stdlib mux skeleton with middleware, `/healthz` and `/readyz`, goose and SQLC tooling, Compose (postgres, redis, api, worker, web skeleton), `.golangci.yml`, `.coderabbit.yaml`, CI, Makefile, `context.md`, README. *Gate:* `make up` healthy, CI green.
- **Phase 1, PubAPI client:** `chesscom` package with serial limiter, conditional GET, retries, typed models, fixtures and tests, `cmd/probe`. *Gate:* client tests green; a live probe of one real username works (or is logged as BLOCKED).
- **Phase 2, PGN and facts:** library evaluation and decision, `pgn` package, fact extraction, fuzz tests, benchmarks, golden tests. *Gate:* facts correct on real PGNs, benchmarks recorded.
- **Phase 3, Analysis engine:** metrics, scoring, shrinkage, archetype, tier, strengths and weaknesses, embedded `scoring.json`, versioning. *Gate:* exhaustive unit tests; deterministic outputs.
- **Phase 4, Persistence, jobs, worker, calibration:** sqlc queries, store, Postgres job queue, worker, progress, dedupe, retries, analyze/status/analysis endpoints, calibration pass and `reports/calibration.md`, tuned `scoring.json`. *Gate:* end-to-end analysis of a real player; calibration recorded; job concurrency tests green.
- **Phase 5, Redis, refresh, compare:** read-through cache with singleflight, rate limiting, refresh semantics with cooldown, compare endpoint, reanalyze subcommand. *Gate:* cache, cooldown and fail-closed tests green.
- **Phase 6, AI:** LLM interface, Gemini client, insights generation with validation and fallback, SSE coach chat, guardrails, caps. *Gate:* fake-LLM tests, injection tests, no-key fallback verified.
- **Phase 7, Frontend:** all screens per `design.md`, polling, streaming chat, compare, error states, accessibility. *Gate:* `next build` passes; every screen works against the real API.
- **Phase 8, Hardening and demo:** security pass, query plans and indexes, load smoke test, accessibility audit, feedback endpoint and form, README (run in under 10 minutes), `make demo`, final CodeRabbit pass on the full diff, `DEMO.md` script, final `context.md` cleanup. *Gate:* clean clone to working demo; CI green; everything tagged.
- **Phase 9, optional: RabbitMQ transport (only if the human asks):** add a `jobs.Transport` adapter using the **outbox pattern** (write the job row and an outbox row in one transaction; a relay publishes with publisher confirms), manual consumer acks with prefetch 1 (keeps upstream serial), a dead-letter exchange and TTL retry queues, idempotent handlers, a Compose profile and a CI service container. Job state and progress stay in Postgres. Keep the Postgres queue as the default.

---

## 18. Out of Scope

User accounts and login, payments or ads, engine-based move analysis (Stockfish), other chess sites, real-time spectating, cloud infrastructure code, mobile apps, anything that uses undocumented Chess.com endpoints. Engine-assisted analysis can be a later stretch.

---

## 19. Definition of Done

- `make up` runs the full system locally; analysing a real username produces a card, radar, strengths and weaknesses, AI insights (or the deterministic fallback), an "As of" date, and a working Refresh and Coach chat.
- All numbers trace to real data through deterministic, tested code; calibration is documented.
- Upstream etiquette is verified by tests: serial requests, contact User-Agent, conditional GETs, backoff.
- Lint, tests with `-race`, `govulncheck` and CI are green; the codebase is idiomatic, with a CodeRabbit review round per phase logged in `context.md`.
- History is many small commits with a tag per phase.

Remember: **real data, honest numbers, idiomatic Go.**
