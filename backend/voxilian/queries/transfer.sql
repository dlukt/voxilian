-- Lock every affected root and container ancestor in ID order before
-- changing any placement. Recheck ancestry under the graph lock.
-- name: LockTransferItems :many
WITH RECURSIVE objects(id) AS (
    SELECT unnest(sqlc.arg(ids)::bigint[])
    UNION
    SELECT l.container_item_id FROM objects o JOIN item_locations l ON l.item_id=o.id
    WHERE l.kind=4
)
SELECT i.* FROM item_instances i WHERE i.id IN (SELECT id FROM objects)
ORDER BY i.id FOR UPDATE;

-- name: ReadTransferLocations :many
SELECT * FROM item_locations WHERE item_id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY item_id;

-- name: HasTransferProtection :one
SELECT EXISTS (
    SELECT 1 FROM item_pk_protections
    WHERE item_id = ANY(sqlc.arg(ids)::bigint[])
      AND expires_at > sqlc.arg(instant)::timestamptz
) AS protected;
