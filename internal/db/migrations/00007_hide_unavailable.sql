-- +goose Up
-- Hide songs at the services that cannot be downloaded (DRM, preview only, blocked).
ALTER TABLE users ADD COLUMN hide_unavailable boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE users DROP COLUMN hide_unavailable;
