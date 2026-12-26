-- World ownership uses the two-integer advisory key space (VXLN, 1),
-- disjoint from the bigint item and mob locks. Keep all uses identical.
-- name: TryClaimWorld :one
SELECT pg_try_advisory_xact_lock(1448627278, 1)::boolean AS claimed;

-- The migration session must remain exclusive between goose transactions.
-- name: TryLockRelease :one
SELECT pg_try_advisory_lock(1448627278, 1)::boolean AS locked;

-- name: UnlockRelease :one
SELECT pg_advisory_unlock(1448627278, 1)::boolean AS released;

-- name: ReplaceWorldOwner :one
INSERT INTO world_owner DEFAULT VALUES
ON CONFLICT (singleton) DO UPDATE SET epoch = excluded.epoch
RETURNING epoch;

-- name: HoldWorld :exec
SELECT pg_advisory_lock_shared(1448627278, 1);

-- name: OwnsWorld :one
SELECT EXISTS (SELECT 1 FROM world_owner WHERE epoch = $1);
