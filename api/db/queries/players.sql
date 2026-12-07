-- name: UpsertPlayer :one
INSERT INTO players (
    username, player_id, display_username, profile, avatar_url, country_code,
    title, status, joined_at, fetched_at, updated_at
) VALUES (
    @username, @player_id, @display_username, @profile, @avatar_url, @country_code,
    @title, @status, @joined_at, @fetched_at, now()
)
ON CONFLICT (username) DO UPDATE SET
    player_id = COALESCE(EXCLUDED.player_id, players.player_id),
    display_username = EXCLUDED.display_username,
    profile = EXCLUDED.profile,
    avatar_url = EXCLUDED.avatar_url,
    country_code = EXCLUDED.country_code,
    title = EXCLUDED.title,
    status = EXCLUDED.status,
    joined_at = COALESCE(EXCLUDED.joined_at, players.joined_at),
    fetched_at = EXCLUDED.fetched_at,
    updated_at = now()
RETURNING *;

-- name: GetPlayerByUsername :one
SELECT * FROM players WHERE username = @username;

-- name: GetPlayerByID :one
SELECT * FROM players WHERE id = @id;

-- name: SearchPlayers :many
SELECT * FROM players
WHERE username LIKE @prefix || '%'
ORDER BY updated_at DESC
LIMIT @lim;

-- name: FeaturedPlayers :many
SELECT * FROM players
ORDER BY updated_at DESC
LIMIT @lim;

-- name: DeletePlayerByUsername :execrows
DELETE FROM players WHERE username = @username;
