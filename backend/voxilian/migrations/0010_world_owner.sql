-- +goose Up
-- The row survives an unclean shutdown. A new process replaces the
-- epoch only under the exclusive database-local world advisory lock.
CREATE TABLE world_owner (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    epoch UUID NOT NULL DEFAULT gen_random_uuid()
);

-- +goose Down
DROP TABLE world_owner;
