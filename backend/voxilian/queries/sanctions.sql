-- Check current state without fetching private reason strings. A
-- missing principal must yield no row, distinct from an allowed one.
-- name: AccountBanned :one
SELECT EXISTS (
    SELECT 1 FROM bans b
    WHERE b.account_id = a.id
      AND (b.expires_at IS NULL OR b.expires_at > sqlc.arg(at_time)::timestamptz)
)::boolean AS active FROM accounts a WHERE a.id = sqlc.arg(account_id);

-- name: CharacterMuted :one
SELECT EXISTS (
    SELECT 1 FROM mutes m
    WHERE m.account_id = c.account_id
      AND (m.expires_at IS NULL OR m.expires_at > sqlc.arg(at_time)::timestamptz)
)::boolean AS active FROM characters c
WHERE c.id = sqlc.arg(character_id) AND c.deleted_at IS NULL;
