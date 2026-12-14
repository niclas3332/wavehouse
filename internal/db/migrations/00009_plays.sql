-- +goose Up
-- Listening history. id comes from the player (a play is sent again with the
-- final listened time). A play counts from 30 s or when the song ended.
CREATE TABLE plays (
    id         text PRIMARY KEY,
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id   text NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    ms_played  integer NOT NULL DEFAULT 0,
    completed  boolean NOT NULL DEFAULT false,
    skipped    boolean NOT NULL DEFAULT false,
    context    text NOT NULL DEFAULT ''
);
CREATE INDEX plays_user_time ON plays (user_id, started_at DESC);
CREATE INDEX plays_time ON plays (started_at DESC);
CREATE INDEX plays_track ON plays (track_id);

-- +goose Down
DROP TABLE plays;
