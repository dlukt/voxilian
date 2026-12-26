-- Read levels 1..16 and one more as a corruption sentinel. A child
-- has exactly one location and a direct root cannot be its descendant.
-- name: ListItemContents :many
WITH RECURSIVE tree AS (
    SELECT l.container_item_id::bigint AS root_id, l.item_id, 1::integer AS depth
    FROM item_locations AS l
    WHERE l.kind = 4 AND l.container_item_id = ANY(sqlc.arg(roots)::bigint[])
    UNION ALL
    SELECT t.root_id, l.item_id, t.depth + 1
    FROM tree t JOIN item_locations l ON l.container_item_id = t.item_id
    WHERE l.kind = 4 AND t.depth <= 16
)
SELECT t.root_id::bigint AS root_id, t.depth::integer AS depth,
       l.container_item_id AS parent_id, l.slot, i.id, i.revision, i.proto, i.qty, i.hits, i.enchants
FROM tree t JOIN item_instances i ON i.id=t.item_id JOIN item_locations l ON i.id=l.item_id
ORDER BY t.depth, i.id
LIMIT NULLIF(sqlc.arg(max_rows)::integer, 0);
