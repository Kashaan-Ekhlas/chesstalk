-- name: InsertLLMUsage :exec
INSERT INTO llm_usage (kind, model, prompt_tokens, output_tokens)
VALUES (@kind, @model, @prompt_tokens, @output_tokens);

-- name: CountLLMUsageSince :one
SELECT count(*) FROM llm_usage WHERE created_at >= @since;
