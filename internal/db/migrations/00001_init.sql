-- +goose Up

CREATE TABLE users (
    id            text PRIMARY KEY,
    username      text NOT NULL,
    password_hash text NOT NULL,
    is_admin      boolean NOT NULL DEFAULT false,
    locale        text NOT NULL DEFAULT '',          -- '' = browser language
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_username ON users (lower(username));

CREATE TABLE sessions (
    token_hash   text PRIMARY KEY,
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);

-- Settings of the server (one row), changed by admins.
CREATE TABLE app_settings (
    id                    boolean PRIMARY KEY DEFAULT true CHECK (id),
    tolerance_percent     numeric NOT NULL DEFAULT 5,    -- allowed duration difference in percent ...
    tolerance_min_seconds numeric NOT NULL DEFAULT 3,    -- ... but at least this many seconds
    min_match_score       integer NOT NULL DEFAULT 60,   -- 0..100, below: review list
    silence_threshold_db  numeric NOT NULL DEFAULT -50,
    silence_min_seconds   numeric NOT NULL DEFAULT 0.5,
    sync_interval_hours   integer NOT NULL DEFAULT 6
);
INSERT INTO app_settings DEFAULT VALUES;

-- cookies.txt for yt-dlp: user_id NULL = global (admin), else per user.
CREATE TABLE ytdlp_cookies (
    scope      text PRIMARY KEY,                     -- 'global' or user id
    content    bytea NOT NULL,                       -- encrypted
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The shared library. A row exists once the audio file is ready.
CREATE TABLE tracks (
    id            text PRIMARY KEY,
    title         text NOT NULL,
    artist        text NOT NULL DEFAULT '',
    album         text NOT NULL DEFAULT '',
    duration_ms   integer NOT NULL DEFAULT 0,
    isrc          text,
    source        text NOT NULL CHECK (source IN ('youtube', 'upload')),
    youtube_id    text UNIQUE,
    file_path     text NOT NULL,                     -- relative to MEDIA_DIR
    size_bytes    bigint NOT NULL DEFAULT 0,
    cover_path    text,                              -- relative to DATA_DIR
    trim_start_ms integer NOT NULL DEFAULT 0,
    trim_end_ms   integer NOT NULL DEFAULT 0,
    added_by      text REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tracks_created ON tracks (created_at DESC);
CREATE INDEX tracks_search ON tracks USING gin (to_tsvector('simple', title || ' ' || artist || ' ' || album));

-- Songs of a playlist source (Spotify via YourSpotify or OAuth, YouTube).
-- Shared by all users: the same Spotify track is matched only once.
CREATE TABLE external_items (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source      text NOT NULL CHECK (source IN ('spotify', 'youtube')),
    external_id text NOT NULL,                       -- Spotify track id / YouTube video id
    title       text NOT NULL DEFAULT '',
    artist      text NOT NULL DEFAULT '',
    album       text NOT NULL DEFAULT '',
    duration_ms integer NOT NULL DEFAULT 0,
    isrc        text,
    cover_url   text,
    -- pending → matching → downloading → done; needs_review (no safe match), failed
    status      text NOT NULL DEFAULT 'pending',
    youtube_id  text,                                -- chosen video
    track_id    text REFERENCES tracks (id) ON DELETE SET NULL,
    candidates  jsonb NOT NULL DEFAULT '[]'::jsonb,  -- match candidates for the review list
    error       text NOT NULL DEFAULT '',
    requested_by text REFERENCES users (id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source, external_id)
);
CREATE INDEX external_items_status ON external_items (status, updated_at DESC);
CREATE INDEX external_items_youtube ON external_items (youtube_id);

-- Connections of a user to playlist sources.
CREATE TABLE source_accounts (
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('yourspotify', 'spotify')),
    base_url   text NOT NULL DEFAULT '',
    secret     bytea NOT NULL,                       -- encrypted JSON (API key or OAuth tokens)
    label      text NOT NULL DEFAULT '',             -- e.g. Spotify display name
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

CREATE TABLE playlists (
    id             text PRIMARY KEY,
    owner_id       text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name           text NOT NULL,
    description    text NOT NULL DEFAULT '',
    image_url      text,
    source         text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'youtube', 'yourspotify', 'spotify')),
    source_ref     text NOT NULL DEFAULT '',         -- playlist id or URL at the source
    source_version text NOT NULL DEFAULT '',         -- e.g. latestVersionId / snapshot_id
    sync_enabled   boolean NOT NULL DEFAULT false,
    last_synced_at timestamptz,
    sync_error     text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX playlists_owner ON playlists (owner_id, lower(name));
CREATE UNIQUE INDEX playlists_source ON playlists (owner_id, source, source_ref) WHERE source <> 'manual';

-- Entry of a playlist: a library track (manual playlists) or a source item.
CREATE TABLE playlist_items (
    playlist_id      text NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    position         integer NOT NULL,
    track_id         text REFERENCES tracks (id) ON DELETE CASCADE,
    external_item_id bigint REFERENCES external_items (id) ON DELETE CASCADE,
    added_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (playlist_id, position),
    CHECK ((track_id IS NULL) <> (external_item_id IS NULL))
);
CREATE INDEX playlist_items_track ON playlist_items (track_id);
CREATE INDEX playlist_items_external ON playlist_items (external_item_id);

CREATE TABLE likes (
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id   text NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, track_id)
);

-- Uploaded files waiting for processing, and their result.
CREATE TABLE uploads (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     text REFERENCES users (id) ON DELETE SET NULL,
    file_name   text NOT NULL,
    status      text NOT NULL DEFAULT 'pending',     -- pending, done, failed
    error       text NOT NULL DEFAULT '',
    track_id    text REFERENCES tracks (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE uploads, likes, playlist_items, playlists, source_accounts, external_items, tracks, ytdlp_cookies,
    app_settings, sessions, users;
