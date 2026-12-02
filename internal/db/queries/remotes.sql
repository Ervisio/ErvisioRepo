-- Saved credentials of other Git servers (internal/remotes).

-- name: InsertRemoteCredential :one
INSERT INTO remote_credentials (id, owner_id, name, provider, host, kind, username, secret, public_key, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: GetRemoteCredential :one
SELECT sqlc.embed(c), n.name AS owner_name, n.kind AS owner_kind
FROM remote_credentials c
JOIN namespaces n ON n.id = c.owner_id
WHERE c.id = $1;

-- name: ListRemoteCredentials :many
SELECT sqlc.embed(c), n.name AS owner_name, n.kind AS owner_kind
FROM remote_credentials c
JOIN namespaces n ON n.id = c.owner_id
WHERE c.owner_id = $1
ORDER BY lower(c.name);

-- name: UpdateRemoteCredential :one
UPDATE remote_credentials
SET name = $2, username = $3, secret = $4, public_key = $5, host_key = $6, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: PinRemoteCredentialHostKey :execrows
-- Trust on first use: the host key is recorded only while none is.
UPDATE remote_credentials SET host_key = $2, updated_at = now()
WHERE id = $1 AND host_key = '';

-- name: TouchRemoteCredential :exec
UPDATE remote_credentials SET last_used_at = now() WHERE id = $1;

-- name: DeleteRemoteCredential :execrows
DELETE FROM remote_credentials WHERE id = $1;

-- name: CountRemoteCredentialUses :one
-- Links and upstreams that need the credential to keep working.
SELECT (SELECT count(*) FROM remote_links l WHERE l.credential_id = $1)
     + (SELECT count(*) FROM repo_upstreams u WHERE u.credential_id = $1);

-- name: SetRemoteCredentialCheck :exec
UPDATE remote_credentials
SET last_checked_at = now(), last_check_ok = $2, last_check_error = $3
WHERE id = $1;
