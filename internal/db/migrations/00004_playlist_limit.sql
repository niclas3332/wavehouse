-- +goose Up
-- Imported playlists can keep only the newest N songs (NULL: all).
ALTER TABLE playlists ADD COLUMN item_limit integer CHECK (item_limit > 0);

-- +goose Down
ALTER TABLE playlists DROP COLUMN item_limit;
