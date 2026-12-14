-- +goose Up
-- Playlist images are stored on disk: image_url stays the address at the
-- source, image_path is the file (relative to the data directory) and
-- image_source the address the file was loaded from.
ALTER TABLE playlists ADD COLUMN image_path text, ADD COLUMN image_source text;

-- +goose Down
ALTER TABLE playlists DROP COLUMN image_path, DROP COLUMN image_source;
