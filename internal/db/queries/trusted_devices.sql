-- Browsers that skip the second factor (internal/identity/devices.go).

-- name: InsertTrustedDevice :exec
INSERT INTO trusted_devices (id, token_hash, user_id, name, ip, user_agent, created_at, last_used_at)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.arg(now), sqlc.arg(now));

-- name: FindTrustedDevice :one
-- The device of the account among the tokens of a cookie.
SELECT id, name, created_at FROM trusted_devices
WHERE user_id = $1 AND token_hash = ANY(sqlc.arg(token_hashes)::bytea[]) AND created_at > sqlc.arg(created_after)
ORDER BY created_at DESC LIMIT 1;

-- name: TouchTrustedDevice :exec
UPDATE trusted_devices SET last_used_at = sqlc.arg(now), ip = $2, user_agent = $3 WHERE id = $1;

-- name: ListTrustedDevices :many
SELECT id, token_hash, name, ip, user_agent, created_at, last_used_at
FROM trusted_devices WHERE user_id = $1 AND created_at > sqlc.arg(created_after)
ORDER BY last_used_at DESC, id;

-- name: RenameTrustedDevice :execrows
UPDATE trusted_devices SET name = sqlc.arg(name) WHERE id = $1 AND user_id = $2;

-- name: DeleteTrustedDevice :execrows
DELETE FROM trusted_devices WHERE id = $1 AND user_id = $2;

-- name: DeleteUserTrustedDevices :execrows
DELETE FROM trusted_devices WHERE user_id = $1;

-- name: DeleteOldTrustedDevices :exec
-- Keeps the newest devices of an account.
DELETE FROM trusted_devices d WHERE d.user_id = $1 AND d.id NOT IN (
    SELECT k.id FROM trusted_devices k WHERE k.user_id = $1 ORDER BY k.created_at DESC, k.id LIMIT sqlc.arg(keep));

-- name: DeleteExpiredTrustedDevices :execrows
DELETE FROM trusted_devices WHERE created_at <= sqlc.arg(created_before);
