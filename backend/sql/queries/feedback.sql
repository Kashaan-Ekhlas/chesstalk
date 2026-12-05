-- name: InsertFeedback :one
INSERT INTO feedback (message, rating)
VALUES (@message, @rating)
RETURNING *;
