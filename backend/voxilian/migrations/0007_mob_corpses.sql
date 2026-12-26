-- +goose Up
-- Visible for three minutes. Keep the durable operation and the
-- immutable list of originally minted roots past that deadline.
CREATE TABLE mob_corpses (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    operation UUID NOT NULL UNIQUE,
    kill_id BIGINT NOT NULL UNIQUE REFERENCES kills (id),
    killer_id BIGINT NOT NULL REFERENCES characters (id),
    mob_id INTEGER NOT NULL REFERENCES mob_protos (id),
    pos_x BIGINT NOT NULL,
    pos_y BIGINT NOT NULL,
    pos_z BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    drops JSONB NOT NULL,
    item_ids BIGINT[] NOT NULL,
    CHECK (expires_at = created_at + interval '180 seconds'),
    CHECK (jsonb_typeof(drops) = 'array'),
    CHECK (cardinality(item_ids) BETWEEN 0 AND 256),
    CHECK (jsonb_array_length(drops) = cardinality(item_ids))
);
CREATE INDEX mob_corpses_expiry_idx ON mob_corpses (expires_at, id);

-- +goose Down
DROP TABLE mob_corpses;
