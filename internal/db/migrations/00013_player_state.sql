-- +goose Up
-- One player per user, shared by all devices (like Spotify Connect): queue,
-- song, position and the device that plays the sound.
CREATE TABLE player_state (
    user_id       text PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    queue         text[] NOT NULL DEFAULT '{}',   -- track ids in play order
    original      text[] NOT NULL DEFAULT '{}',   -- order before shuffling
    idx           integer NOT NULL DEFAULT 0,
    position_ms   integer NOT NULL DEFAULT 0,     -- at updated_at
    playing       boolean NOT NULL DEFAULT false,
    shuffle       boolean NOT NULL DEFAULT false,
    repeat        text NOT NULL DEFAULT 'off',
    context       jsonb,                          -- {label, href}: where the queue came from
    active_device text NOT NULL DEFAULT '',       -- device that plays the sound ('' = none)
    volume        double precision NOT NULL DEFAULT 0.9, -- volume of the active device
    version       bigint NOT NULL DEFAULT 0,      -- +1 on every change
    queue_version bigint NOT NULL DEFAULT 0,      -- +1 when queue or original change
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE player_state;
