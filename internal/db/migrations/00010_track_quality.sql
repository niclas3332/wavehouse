-- +goose Up
-- Quality of the downloaded or uploaded file before it was encoded to AAC 256k,
-- and the genre the service names (NULL: not read yet, '': none).
ALTER TABLE tracks ADD COLUMN source_codec text, ADD COLUMN source_kbps integer, ADD COLUMN source_hz integer,
    ADD COLUMN genre text;

-- +goose Down
ALTER TABLE tracks DROP COLUMN source_codec, DROP COLUMN source_kbps, DROP COLUMN source_hz, DROP COLUMN genre;
