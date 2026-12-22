-- name: InsertSession :exec
INSERT INTO sessions (id, token_hash, user_id, csrf_token, ip, user_agent, expires_at, persistent, confirmed_at, name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetSessionByTokenHash :one
SELECT s.id, s.user_id, s.csrf_token, s.created_at, s.last_seen_at, s.expires_at,
       s.persistent, s.confirmed_at, n.name AS username, u.role, u.suspended_at
FROM sessions s
JOIN users u ON u.id = s.user_id
JOIN namespaces n ON n.id = u.id
WHERE s.token_hash = $1;

-- name: TouchSession :exec
-- Records activity at most once a minute to keep writes low.
UPDATE sessions SET last_seen_at = now()
WHERE id = $1 AND last_seen_at < now() - interval '1 minute';

-- name: ExtendSession :execrows
-- Moves the last instant of a session, once: a concurrent request matches no
-- row.
UPDATE sessions SET expires_at = sqlc.arg(expires_at)
WHERE id = $1 AND expires_at < sqlc.arg(expires_at);

-- name: ConfirmSession :execrows
-- The user proved again who they are.
UPDATE sessions SET confirmed_at = sqlc.arg(confirmed_at)::timestamptz WHERE id = $1 AND user_id = $2;

-- name: SessionDeviceName :one
-- The name of the device behind a session cookie, also when it just expired.
SELECT name FROM sessions WHERE token_hash = $1 AND user_id = $2;

-- name: RenameUserSession :execrows
UPDATE sessions SET name = sqlc.arg(name) WHERE id = $1 AND user_id = $2;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteUserSessions :execrows
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteUserSessionsExcept :execrows
DELETE FROM sessions WHERE user_id = $1 AND id <> sqlc.arg(keep);

-- name: ListUserSessions :many
SELECT id, ip, user_agent, created_at, last_seen_at, expires_at, persistent, name
FROM sessions WHERE user_id = $1 ORDER BY last_seen_at DESC;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at < now() OR last_seen_at < sqlc.arg(idle_before)
    OR (NOT persistent AND last_seen_at < sqlc.arg(temporary_idle_before));
