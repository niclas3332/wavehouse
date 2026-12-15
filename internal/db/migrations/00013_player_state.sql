-- +goose Up
-- The player of each user (queue, song, position), so playback goes on after
-- a reload and on another device.
CREATE TABLE player_state (
    user_id     text PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    queue       text[] NOT NULL DEFAULT '{}',   -- track ids in play order
    original    text[] NOT NULL DEFAULT '{}',   -- order before shuffling
    idx         integer NOT NULL DEFAULT 0,
    position_ms integer NOT NULL DEFAULT 0,
    shuffle     boolean NOT NULL DEFAULT false,
    repeat      text NOT NULL DEFAULT 'off',
    context     jsonb,                          -- {label, href}: where the queue came from
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE player_state;
