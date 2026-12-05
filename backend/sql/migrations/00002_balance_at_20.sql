-- +goose Up
ALTER TABLE game_facts ADD COLUMN balance_at_20 INTEGER;

-- +goose Down
ALTER TABLE game_facts DROP COLUMN balance_at_20;
