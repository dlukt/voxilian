-- +goose Up
ALTER TABLE corpses
    ADD COLUMN was_good BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN consumed BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
-- A rollback must not make consumed bodies actionable again.
UPDATE corpses SET expires_at = LEAST(expires_at, now()) WHERE consumed;
ALTER TABLE corpses
    DROP COLUMN consumed,
    DROP COLUMN was_good;
