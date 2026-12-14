-- +goose Up
-- A service (youtube, soundcloud, bandcamp) that answered with a rate limit:
-- all its jobs wait until "until".
CREATE TABLE source_pauses (
    service text PRIMARY KEY,
    until   timestamptz NOT NULL,
    reason  text NOT NULL DEFAULT ''
);

ALTER TABLE app_settings
    ADD COLUMN parallel_downloads        integer NOT NULL DEFAULT 1,
    ADD COLUMN download_wait_min_seconds integer NOT NULL DEFAULT 5,
    ADD COLUMN download_wait_max_seconds integer NOT NULL DEFAULT 15,
    ADD COLUMN rate_limit_pause_minutes  integer NOT NULL DEFAULT 60;

-- +goose Down
ALTER TABLE app_settings
    DROP COLUMN parallel_downloads,
    DROP COLUMN download_wait_min_seconds,
    DROP COLUMN download_wait_max_seconds,
    DROP COLUMN rate_limit_pause_minutes;
DROP TABLE source_pauses;
