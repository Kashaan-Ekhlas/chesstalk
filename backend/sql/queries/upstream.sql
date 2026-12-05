-- name: GetUpstreamCache :one
SELECT * FROM upstream_cache WHERE url = @url;

-- name: UpsertUpstreamCache :exec
INSERT INTO upstream_cache (url, etag, last_modified, body, checked_at)
VALUES (@url, @etag, @last_modified, @body, @checked_at)
ON CONFLICT (url) DO UPDATE SET
    etag = EXCLUDED.etag,
    last_modified = EXCLUDED.last_modified,
    body = EXCLUDED.body,
    checked_at = EXCLUDED.checked_at;

-- name: TouchUpstreamCache :exec
UPDATE upstream_cache SET checked_at = @checked_at WHERE url = @url;
