-- name: SetUnlicenseAccess :exec
UPDATE users SET can_use_unlicense = $2 WHERE id = $1;

-- name: RevokeUnlicenseGrants :exec
DELETE FROM unlicense_grants WHERE session_id IN (SELECT id FROM sessions WHERE user_id = $1);

-- name: StartUnlicense :execrows
INSERT INTO unlicense_grants(session_id, proof_hash, code_hash, code_until)
SELECT s.id, sqlc.arg(proof_hash), sqlc.arg(code_hash), now() + interval '45 seconds'
FROM sessions s JOIN users u ON u.id = s.user_id JOIN namespaces n ON n.id = u.id
WHERE s.id = sqlc.arg(session_id) AND u.can_use_unlicense AND u.suspended_at IS NULL AND n.kind <> 'bot'
ON CONFLICT (session_id) DO UPDATE SET
    proof_hash = excluded.proof_hash, code_hash = excluded.code_hash, code_until = excluded.code_until;

-- name: RedeemUnlicense :execrows
UPDATE unlicense_grants SET code_hash = NULL, access_hash = sqlc.arg(access_hash)
WHERE proof_hash = sqlc.arg(proof_hash) AND code_hash = sqlc.arg(code_hash) AND code_until > now();

-- name: UnlicenseSession :one
SELECT s.token_hash FROM unlicense_grants g
JOIN sessions s ON s.id = g.session_id JOIN users u ON u.id = s.user_id JOIN namespaces n ON n.id = u.id
WHERE g.access_hash = $1 AND u.can_use_unlicense AND u.suspended_at IS NULL AND n.kind <> 'bot';

-- name: UnlicenseSettingsFor :one
SELECT preferences, provider, sealed_key, claude_key FROM unlicense_settings WHERE user_id = $1;

-- name: SaveUnlicensePreferences :exec
INSERT INTO unlicense_settings (user_id, preferences) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET preferences = excluded.preferences;

-- name: SaveUnlicenseClaudeKey :exec
INSERT INTO unlicense_settings (user_id, claude_key) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET claude_key = excluded.claude_key;

-- name: SaveUnlicenseCredential :exec
INSERT INTO unlicense_settings (user_id, provider, sealed_key) VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE SET provider = excluded.provider, sealed_key = excluded.sealed_key;
