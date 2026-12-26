-- Service metadata stays nullable for pre-existing and non-service events.
-- The listing may be retired in future versions of a vendor's catalog.
-- +goose Up
ALTER TABLE ledger
    ADD COLUMN service_id INTEGER REFERENCES mob_protos (id),
    ADD COLUMN service_scope TEXT,
    ADD COLUMN listing INTEGER CHECK (listing BETWEEN 1 AND 65535);

CREATE INDEX ledger_service_created_idx
    ON ledger (service_id, created_at)
    WHERE service_id IS NOT NULL;

-- +goose Down
DROP INDEX ledger_service_created_idx;
ALTER TABLE ledger
    DROP COLUMN listing,
    DROP COLUMN service_scope,
    DROP COLUMN service_id;
