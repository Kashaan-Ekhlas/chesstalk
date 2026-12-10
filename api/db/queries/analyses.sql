-- name: InsertAnalysis :one
INSERT INTO analyses (
    player_id, schema_version, scoring_version, features_version, window_info,
    as_of, data_through, result, insights, llm_model, prompt_version
) VALUES (
    @player_id, @schema_version, @scoring_version, @features_version, @window_info,
    @as_of, @data_through, @result, @insights, @llm_model, @prompt_version
)
RETURNING *;

-- name: LatestAnalysisByPlayer :one
SELECT * FROM analyses
WHERE player_id = @player_id
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: LatestAnalysisByPlayerTimeClass :one
SELECT * FROM analyses
WHERE player_id = @player_id
  AND (@time_class::text = '' OR window_info->>'time_class' = @time_class::text)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: GetAnalysisByID :one
SELECT * FROM analyses WHERE id = @id;
