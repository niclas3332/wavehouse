-- +goose Up
-- Tempo found by analysing the audio file (NULL: not analysed yet, 0: no tempo found).
ALTER TABLE tracks ADD COLUMN bpm real;

-- +goose Down
ALTER TABLE tracks DROP COLUMN bpm;
