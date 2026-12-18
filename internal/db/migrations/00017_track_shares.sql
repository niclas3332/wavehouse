-- +goose Up
-- Share links: /s/<token> plays the song without a login. One link per user
-- and song; it lives until the user deletes it or the song is deleted.
CREATE TABLE track_shares (
    token      text PRIMARY KEY,
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id   text NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, track_id)
);

-- +goose Down
DROP TABLE track_shares;
