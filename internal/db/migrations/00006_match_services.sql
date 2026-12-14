-- +goose Up
-- Services the matcher searches for songs of YourSpotify and Spotify playlists.
ALTER TABLE app_settings ADD COLUMN match_services text[] NOT NULL DEFAULT '{youtube,soundcloud,bandcamp}';

-- +goose Down
ALTER TABLE app_settings DROP COLUMN match_services;
