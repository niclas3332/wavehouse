-- +goose Up
-- Random id of this installation for the optional telemetry ping (TELEMETRY=true).
ALTER TABLE app_settings ADD COLUMN install_id text;

-- +goose Down
ALTER TABLE app_settings DROP COLUMN install_id;
