# Chess Profile Analyzer

Turn any public Chess.com player into a collectible card: **OVR, ATK, DEF, MNT**, a six-axis
radar, a chess-piece archetype, deterministic strengths and weaknesses, AI-written coaching
insights, and an "Ask the Coach" chat.

Real data, honest numbers, idiomatic Go. Every number on a card is computed by deterministic
Go code from the official Chess.com Published-Data API. The LLM only describes numbers it is
given; it never computes stats.

> Scores are heuristics for insight and fun, not engine-grade evaluations.
> Not affiliated with Chess.com.

## Quick start

```bash
cp .env.example .env
# edit .env: set CHESSCOM_USER_AGENT to include a real contact address
make up
```

- Web: <http://localhost:3080>
- API: <http://localhost:8088>
- Health: <http://localhost:8088/healthz>

No LLM key is required: insights fall back to deterministic template text.

## Stack

- Go (stdlib `net/http` router), PostgreSQL + pgx + SQLC + goose, Redis, Postgres job queue
- Next.js App Router, TypeScript strict, Tailwind, locally-owned shadcn-style components
- Gemini REST API behind a small `llm.Client` interface

## Development

```bash
make test          # unit tests, race detector
make test-integration
make lint
make sqlc
make probe         # live read-only PubAPI probe
make demo
```

See `context.md` for architecture, decisions, API notes, scoring, and phase progress.
See `DEMO.md` for the walkthrough script and `reports/calibration.md` for scoring calibration.

## Data and privacy

Data comes from the [Chess.com Published-Data API](https://www.chess.com/news/view/published-data-api).
Only public data is cached. To request removal of analysed data for a username:

```bash
cd backend && go run ./cmd/worker purge --username <username>
```

## License

Original source code. Piece icons are original SVG work created for this project. No
Chess.com logos, board palettes, piece art or sounds are used.
