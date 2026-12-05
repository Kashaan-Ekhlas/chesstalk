-- +goose Up

CREATE TABLE players (
    id               BIGSERIAL PRIMARY KEY,
    username         TEXT NOT NULL UNIQUE,
    player_id        BIGINT,
    display_username TEXT NOT NULL,
    profile          JSONB NOT NULL DEFAULT '{}'::jsonb,
    avatar_url       TEXT,
    country_code     TEXT,
    title            TEXT,
    status           TEXT NOT NULL DEFAULT 'basic',
    joined_at        TIMESTAMPTZ,
    fetched_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT players_username_lowercase CHECK (username = lower(username)),
    CONSTRAINT players_username_len CHECK (char_length(username) BETWEEN 1 AND 50)
);
CREATE INDEX players_player_id_idx ON players (player_id) WHERE player_id IS NOT NULL;
CREATE INDEX players_updated_at_idx ON players (updated_at DESC);
CREATE INDEX players_username_pattern_idx ON players (username text_pattern_ops);

CREATE TABLE upstream_cache (
    url           TEXT PRIMARY KEY,
    etag          TEXT,
    last_modified TEXT,
    body          BYTEA NOT NULL,
    checked_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE game_facts (
    id                    BIGSERIAL PRIMARY KEY,
    player_id             BIGINT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    game_url              TEXT NOT NULL,
    end_time              TIMESTAMPTZ NOT NULL,
    time_class            TEXT NOT NULL,
    color                 TEXT NOT NULL CHECK (color IN ('white', 'black')),
    result                TEXT NOT NULL CHECK (result IN ('win', 'draw', 'loss')),
    own_result_code       TEXT NOT NULL DEFAULT '',
    opp_result_code       TEXT NOT NULL DEFAULT '',
    own_rating            INTEGER,
    opp_rating            INTEGER,
    plies                 INTEGER NOT NULL,
    eco                   TEXT,
    opening               TEXT,
    accuracy              DOUBLE PRECISION,
    clock_available       BOOLEAN NOT NULL DEFAULT false,
    time_trouble          BOOLEAN NOT NULL DEFAULT false,
    min_clock_ratio       DOUBLE PRECISION,
    captures_30           INTEGER NOT NULL DEFAULT 0,
    checks_30             INTEGER NOT NULL DEFAULT 0,
    castled_side          TEXT NOT NULL DEFAULT '',
    opponent_castled_side TEXT NOT NULL DEFAULT '',
    opposite_castling     BOOLEAN NOT NULL DEFAULT false,
    max_deficit           INTEGER NOT NULL DEFAULT 0,
    max_advantage         INTEGER NOT NULL DEFAULT 0,
    endgame_reached       BOOLEAN NOT NULL DEFAULT false,
    endgame_entry_balance INTEGER NOT NULL DEFAULT 0,
    won_by_mate           BOOLEAN NOT NULL DEFAULT false,
    comeback              BOOLEAN NOT NULL DEFAULT false,
    blown_win             BOOLEAN NOT NULL DEFAULT false,
    time_control          TEXT,
    features_version      INTEGER NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT game_facts_player_game_unique UNIQUE (player_id, game_url)
);
CREATE INDEX game_facts_player_end_idx ON game_facts (player_id, end_time DESC);
CREATE INDEX game_facts_player_class_end_idx ON game_facts (player_id, time_class, end_time DESC);

CREATE TABLE analyses (
    id              BIGSERIAL PRIMARY KEY,
    player_id       BIGINT NOT NULL REFERENCES players (id) ON DELETE CASCADE,
    schema_version  INTEGER NOT NULL,
    scoring_version INTEGER NOT NULL,
    features_version INTEGER NOT NULL,
    window_info     JSONB NOT NULL,
    as_of           TIMESTAMPTZ NOT NULL,
    data_through    TIMESTAMPTZ,
    result          JSONB NOT NULL,
    insights        JSONB,
    llm_model       TEXT,
    prompt_version  TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX analyses_player_created_idx ON analyses (player_id, created_at DESC, id DESC);

CREATE TABLE jobs (
    id           BIGSERIAL PRIMARY KEY,
    kind         TEXT NOT NULL,
    payload      JSONB NOT NULL DEFAULT '{}'::jsonb,
    dedupe_key   TEXT,
    status       TEXT NOT NULL DEFAULT 'queued'
                 CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    attempts     INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 3,
    run_after    TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_by    TEXT,
    locked_at    TIMESTAMPTZ,
    progress     JSONB NOT NULL DEFAULT '{}'::jsonb,
    result       JSONB,
    last_error   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX jobs_active_dedupe_idx ON jobs (dedupe_key)
    WHERE dedupe_key IS NOT NULL AND status IN ('queued', 'running');
CREATE INDEX jobs_claim_idx ON jobs (run_after, id) WHERE status = 'queued';
CREATE INDEX jobs_stale_idx ON jobs (locked_at) WHERE status = 'running';

CREATE TABLE feedback (
    id         BIGSERIAL PRIMARY KEY,
    message    TEXT NOT NULL,
    rating     INTEGER CHECK (rating BETWEEN 1 AND 5),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE llm_usage (
    id            BIGSERIAL PRIMARY KEY,
    kind          TEXT NOT NULL,
    model         TEXT NOT NULL,
    prompt_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX llm_usage_created_idx ON llm_usage (created_at DESC);

-- +goose Down

DROP TABLE IF EXISTS llm_usage;
DROP TABLE IF EXISTS feedback;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS analyses;
DROP TABLE IF EXISTS game_facts;
DROP TABLE IF EXISTS upstream_cache;
DROP TABLE IF EXISTS players;
