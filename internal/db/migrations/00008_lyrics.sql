-- +goose Up
-- Lyrics of a track. body is LRC ("[mm:ss.xx] line") when synced, plain text otherwise.
-- source: lrclib, youtube (subtitles of the video), manual (edited by an admin), none (nothing found).
CREATE TABLE lyrics (
    track_id     text PRIMARY KEY REFERENCES tracks (id) ON DELETE CASCADE,
    synced       boolean NOT NULL DEFAULT false,
    instrumental boolean NOT NULL DEFAULT false,
    body         text NOT NULL DEFAULT '',
    source       text NOT NULL,
    fetched_at   timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE lyrics;
