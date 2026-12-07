-- name: UpsertGameFact :exec
INSERT INTO game_facts (
    player_id, game_url, end_time, time_class, color, result, own_result_code,
    opp_result_code, own_rating, opp_rating, plies, eco, opening, accuracy,
    clock_available, time_trouble, min_clock_ratio, captures_30, checks_30,
    castled_side, opponent_castled_side, opposite_castling, max_deficit,
    max_advantage, endgame_reached, endgame_entry_balance, won_by_mate,
    comeback, blown_win, time_control, balance_at_20, features_version, updated_at
) VALUES (
    @player_id, @game_url, @end_time, @time_class, @color, @result, @own_result_code,
    @opp_result_code, @own_rating, @opp_rating, @plies, @eco, @opening, @accuracy,
    @clock_available, @time_trouble, @min_clock_ratio, @captures_30, @checks_30,
    @castled_side, @opponent_castled_side, @opposite_castling, @max_deficit,
    @max_advantage, @endgame_reached, @endgame_entry_balance, @won_by_mate,
    @comeback, @blown_win, @time_control, @balance_at_20, @features_version, now()
)
ON CONFLICT (player_id, game_url) DO UPDATE SET
    end_time = EXCLUDED.end_time,
    time_class = EXCLUDED.time_class,
    color = EXCLUDED.color,
    result = EXCLUDED.result,
    own_result_code = EXCLUDED.own_result_code,
    opp_result_code = EXCLUDED.opp_result_code,
    own_rating = EXCLUDED.own_rating,
    opp_rating = EXCLUDED.opp_rating,
    plies = EXCLUDED.plies,
    eco = EXCLUDED.eco,
    opening = EXCLUDED.opening,
    accuracy = EXCLUDED.accuracy,
    clock_available = EXCLUDED.clock_available,
    time_trouble = EXCLUDED.time_trouble,
    min_clock_ratio = EXCLUDED.min_clock_ratio,
    captures_30 = EXCLUDED.captures_30,
    checks_30 = EXCLUDED.checks_30,
    castled_side = EXCLUDED.castled_side,
    opponent_castled_side = EXCLUDED.opponent_castled_side,
    opposite_castling = EXCLUDED.opposite_castling,
    max_deficit = EXCLUDED.max_deficit,
    max_advantage = EXCLUDED.max_advantage,
    endgame_reached = EXCLUDED.endgame_reached,
    endgame_entry_balance = EXCLUDED.endgame_entry_balance,
    won_by_mate = EXCLUDED.won_by_mate,
    comeback = EXCLUDED.comeback,
    blown_win = EXCLUDED.blown_win,
    time_control = EXCLUDED.time_control,
    balance_at_20 = EXCLUDED.balance_at_20,
    features_version = EXCLUDED.features_version,
    updated_at = now();

-- name: ListGameFactsByPlayer :many
SELECT * FROM game_facts
WHERE player_id = @player_id
ORDER BY end_time DESC, id DESC;

-- name: ListGameFactsByPlayerAndClass :many
SELECT * FROM game_facts
WHERE player_id = @player_id AND time_class = @time_class
ORDER BY end_time DESC, id DESC;

-- name: CountGameFactsByPlayer :one
SELECT count(*) FROM game_facts WHERE player_id = @player_id;

-- name: ListPlayersWithFacts :many
SELECT DISTINCT player_id FROM game_facts ORDER BY player_id;

-- name: ListGameURLsByPlayer :many
SELECT game_url FROM game_facts WHERE player_id = @player_id;
