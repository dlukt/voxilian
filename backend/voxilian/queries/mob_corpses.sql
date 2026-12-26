-- Take a transaction-local lock even when there is no materialized row.
-- Retrying the UUID waits for an ambiguous earlier commit to resolve.
-- name: LockMobOperation :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(operation)::uuid::text, 0));

-- name: GetMobOperation :one
SELECT * FROM mob_corpses WHERE operation = $1;

-- name: CreateMobCorpse :one
INSERT INTO mob_corpses (
    operation, kill_id, killer_id, mob_id,
    pos_x, pos_y, pos_z, created_at, expires_at, drops, item_ids
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
RETURNING *;

-- name: ListLiveMobCorpses :many
SELECT id, mob_id, pos_x, pos_y, pos_z, created_at, expires_at
FROM mob_corpses
WHERE expires_at > sqlc.arg(as_of)
  AND (sqlc.arg(all_positions)::boolean OR
       (pos_x = sqlc.arg(x)::bigint AND pos_y = sqlc.arg(y)::bigint AND pos_z = sqlc.arg(z)::bigint))
ORDER BY id;

-- name: ListOriginalLoot :many
SELECT i.id, i.revision, i.proto, i.qty, i.hits, i.enchants
FROM item_instances i JOIN item_locations l ON i.id = l.item_id
WHERE i.id = ANY(sqlc.arg(item_ids)::bigint[]) AND i.revision = 0 AND i.qty > 0
  AND l.kind = 1 AND l.pos_x = sqlc.arg(x)::bigint
  AND l.pos_y = sqlc.arg(y)::bigint AND l.pos_z = sqlc.arg(z)::bigint
ORDER BY i.id;
