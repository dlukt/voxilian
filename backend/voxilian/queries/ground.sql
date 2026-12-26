-- name: ListGroundItems :many
SELECT i.id, i.proto, i.qty, i.hits, i.enchants, i.revision, l.pos_x, l.pos_y, l.pos_z,
       p.victim_character_id, p.expires_at
FROM item_instances AS i
JOIN item_locations AS l ON l.item_id = i.id
LEFT JOIN item_pk_protections AS p ON p.item_id = i.id AND p.expires_at > sqlc.arg(as_of)
WHERE l.kind = 1 AND i.qty > 0
  AND (sqlc.arg(all_positions)::boolean OR
       (l.pos_x = sqlc.arg(x)::bigint AND l.pos_y = sqlc.arg(y)::bigint AND l.pos_z = sqlc.arg(z)::bigint))
ORDER BY i.id;

-- name: ListLiveCorpses :many
SELECT * FROM corpses
WHERE NOT consumed AND expires_at > sqlc.arg(as_of)
  AND (sqlc.arg(all_positions)::boolean OR
       (pos_x = sqlc.arg(x)::bigint AND pos_y = sqlc.arg(y)::bigint AND pos_z = sqlc.arg(z)::bigint))
ORDER BY id;
