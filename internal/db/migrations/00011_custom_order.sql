-- +goose Up
-- Own order of an imported playlist (the position follows the source) and of
-- the liked songs. NULL: not placed yet (new songs).
ALTER TABLE playlist_items ADD COLUMN custom_rank integer;
ALTER TABLE likes ADD COLUMN rank integer;

-- +goose Down
ALTER TABLE playlist_items DROP COLUMN custom_rank;
ALTER TABLE likes DROP COLUMN rank;
