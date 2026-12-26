-- M1-T7b: item aggregate CAS statements (spec §8.1).
-- ONLY this file may contain UPDATE item_instances. Root CAS first,
-- then (for container edges) advisory serialization + ancestry check,
-- then location upsert — all in one transaction. No generic item
-- updater, no item DELETE, no proto mutation.

-- name: CASUpdateItemSnapshot :one
UPDATE item_instances
SET
    qty = sqlc.arg(qty),
    hits = sqlc.arg(hits),
    enchants = sqlc.arg(enchants),
    revision = sqlc.arg(expected_revision)::bigint + 1
WHERE id = sqlc.arg(id)
  AND revision = sqlc.arg(expected_revision)::bigint
  -- A fully consumed root has no live location. Do not resurrect
  -- it even when the caller knows the current tombstone revision.
  AND (qty <> 0 OR EXISTS (
      SELECT 1 FROM item_locations AS loc
      WHERE loc.item_id = item_instances.id
  ))
RETURNING revision;

-- name: LockItemContainmentGraph :exec
SELECT pg_advisory_xact_lock(sqlc.arg(lock_key));

-- WouldCreateItemContainmentCycle follows destination-container ancestry
-- through kind=4 location rows. True when the destination IS the moving
-- item, an ancestor equals it, or the ancestry is already cyclic.
-- The visited array guarantees termination even on corrupt cyclic data:
-- a cyclic branch emits exactly one cycle=true row and stops expanding.
-- name: WouldCreateItemContainmentCycle :one
WITH RECURSIVE chain(current_id, visited, cycle) AS (
    SELECT
        sqlc.arg(destination_container_id)::bigint,
        ARRAY[sqlc.arg(destination_container_id)::bigint],
        false
    UNION
    SELECT
        l.container_item_id,
        chain.visited || l.container_item_id,
        (l.container_item_id = ANY (chain.visited))
    FROM item_locations l
    JOIN chain ON l.item_id = chain.current_id
    WHERE l.kind = 4
      AND l.container_item_id IS NOT NULL
      AND NOT chain.cycle
)
SELECT EXISTS (
    SELECT 1 FROM chain
    WHERE cycle OR current_id = sqlc.arg(moving_item_id)::bigint
);

-- Debits apply only to an exact live stack in the character's own
-- inventory. A stale owner, count, prototype or revision fails CAS.
-- name: CASConsumeItem :one
UPDATE item_instances AS i
SET qty = i.qty - sqlc.arg(amount)::integer, revision = i.revision + 1
WHERE i.id = sqlc.arg(item_id)::bigint
  AND i.revision = sqlc.arg(expected_revision)::bigint
  AND i.proto = sqlc.arg(proto)::integer
  AND i.qty = sqlc.arg(before_qty)::integer
  AND sqlc.arg(amount)::integer BETWEEN 1 AND i.qty
  AND EXISTS (
      SELECT 1 FROM item_locations AS loc
      WHERE loc.item_id = i.id AND loc.kind = 0
        AND loc.character_id = sqlc.arg(owner_id)::bigint
  )
RETURNING i.qty;

-- Keep the zero-quantity root to preserve existing ledger foreign keys.
-- Caller holds the containment lock and has already advanced the root.
-- name: RetireConsumedLocation :execrows
DELETE FROM item_locations AS loc
WHERE loc.item_id = sqlc.arg(item_id)::bigint
  AND loc.kind = 0 AND loc.character_id = sqlc.arg(owner_id)::bigint
  AND NOT EXISTS (
      SELECT 1 FROM item_locations AS child
      WHERE child.container_item_id = loc.item_id
  );
