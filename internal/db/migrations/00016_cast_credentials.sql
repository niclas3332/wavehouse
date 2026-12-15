-- +goose Up
-- Pairings with speakers that pair once with a code (Apple TV): the long-term
-- keys, encrypted with the app secret. They belong to the server, so every
-- user can play on the speaker afterwards.
CREATE TABLE cast_credentials (
    speaker_id text PRIMARY KEY,
    name       text NOT NULL DEFAULT '',
    creds      bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE cast_credentials;
