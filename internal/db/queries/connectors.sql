-- MCP connectors (docs/MCP-PLAN.md M1-M2): self-registered OAuth clients,
-- connector grants, their access and refresh tokens.

-- name: InsertConnectorClient :exec
INSERT INTO oauth_apps (id, client_id, kind, name, homepage_url, logo_url, callback_urls)
VALUES ($1, $2, 'connector', $3, $4, $5, $6);

-- name: TouchOAuthApp :exec
UPDATE oauth_apps SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: ListConnectorClients :many
SELECT a.id, a.client_id, a.name, a.homepage_url, a.logo_url, a.callback_urls, a.created_at, a.last_used_at,
       (SELECT count(*) FROM connector_grants g WHERE g.app_id = a.id)::bigint AS users
FROM oauth_apps a
WHERE a.kind = 'connector'
ORDER BY a.last_used_at DESC NULLS LAST, a.created_at DESC;

-- name: DeleteConnectorClient :one
DELETE FROM oauth_apps WHERE client_id = $1 AND kind = 'connector' RETURNING id, name;

-- name: DeleteStaleConnectorClients :execrows
-- Clients registered before `before` and never used by any grant.
DELETE FROM oauth_apps a
WHERE a.kind = 'connector' AND a.last_used_at IS NULL AND a.created_at < sqlc.arg(before)
  AND NOT EXISTS (SELECT 1 FROM connector_grants g WHERE g.app_id = a.id);

-- name: GetConnectorGrantByUser :one
SELECT * FROM connector_grants WHERE app_id = $1 AND user_id = $2;

-- name: UpsertConnectorGrant :one
INSERT INTO connector_grants (id, user_id, app_id, permissions, repo_selection, repo_ids, owner_ids, destructive)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (app_id, user_id) DO UPDATE
SET permissions = EXCLUDED.permissions, repo_selection = EXCLUDED.repo_selection, repo_ids = EXCLUDED.repo_ids,
    owner_ids = EXCLUDED.owner_ids, destructive = EXCLUDED.destructive, updated_at = now()
RETURNING *, (xmax = 0)::boolean AS inserted;

-- name: GetConnectorGrantAuth :one
-- The grant behind a connector token, with its client.
SELECT g.id, g.user_id, g.app_id, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       a.client_id
FROM connector_grants g
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.id = $1;

-- name: TouchConnectorGrant :exec
UPDATE connector_grants SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: ListUserConnectorGrants :many
-- reconnect_needed: no sign-in of the client is valid any more.
SELECT g.id, g.user_id, g.app_id, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.created_at, g.updated_at, g.last_used_at,
       a.client_id, a.name AS client_name, a.homepage_url, a.logo_url, a.callback_urls,
       (NOT EXISTS (SELECT 1 FROM oauth_refresh_tokens r
                    WHERE r.grant_id = g.id AND r.used_at IS NULL AND r.expires_at > now())
        AND NOT EXISTS (SELECT 1 FROM oauth_codes c
                        WHERE c.connector_grant_id = g.id AND c.used_at IS NULL AND c.expires_at > now()))::boolean
           AS reconnect_needed
FROM connector_grants g
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.user_id = $1
ORDER BY g.last_used_at DESC NULLS LAST, g.created_at DESC;

-- name: GetUserConnectorGrant :one
SELECT g.id, g.user_id, g.app_id, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.created_at, g.updated_at, g.last_used_at,
       a.client_id, a.name AS client_name, a.homepage_url, a.logo_url, a.callback_urls,
       (NOT EXISTS (SELECT 1 FROM oauth_refresh_tokens r
                    WHERE r.grant_id = g.id AND r.used_at IS NULL AND r.expires_at > now())
        AND NOT EXISTS (SELECT 1 FROM oauth_codes c
                        WHERE c.connector_grant_id = g.id AND c.used_at IS NULL AND c.expires_at > now()))::boolean
           AS reconnect_needed
FROM connector_grants g
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.user_id = $1 AND g.id = sqlc.arg(grant_id);

-- name: UpdateConnectorGrant :execrows
UPDATE connector_grants
SET permissions = sqlc.arg(permissions), repo_selection = sqlc.arg(repo_selection), repo_ids = sqlc.arg(repo_ids),
    owner_ids = sqlc.arg(owner_ids), destructive = sqlc.arg(destructive), updated_at = now()
WHERE user_id = sqlc.arg(user_id) AND id = sqlc.arg(grant_id);

-- name: DeleteUserConnectorGrant :one
DELETE FROM connector_grants WHERE user_id = $1 AND id = sqlc.arg(grant_id) RETURNING app_id;

-- name: DeleteConnectorGrant :execrows
DELETE FROM connector_grants WHERE id = $1;

-- name: InsertConnectorCode :exec
INSERT INTO oauth_codes (code_hash, app_id, user_id, redirect_uri, redirect_given, scopes, code_challenge, expires_at,
                         resource, connector_grant_id)
VALUES ($1, $2, $3, $4, true, $5, $6, $7, $8, $9);

-- name: InsertConnectorToken :exec
INSERT INTO tokens (id, user_id, name, token_hash, hint, scopes, expires_at, connector_grant_id, connector_family_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: DeleteExpiredConnectorTokens :exec
DELETE FROM tokens WHERE connector_grant_id = $1 AND expires_at < now();

-- name: GetConnectorTokenByHash :one
-- A connector access token with the client it was issued to.
SELECT t.id, t.connector_grant_id, a.client_id
FROM tokens t
JOIN connector_grants g ON g.id = t.connector_grant_id
JOIN oauth_apps a ON a.id = g.app_id
WHERE t.token_hash = $1;

-- name: InsertRefreshToken :exec
INSERT INTO oauth_refresh_tokens (token_hash, grant_id, family_id, expires_at) VALUES ($1, $2, $3, $4);

-- name: LockConnectorGrantOfToken :exec
-- Taken before the row of a refresh token: a rotation of the same family that
-- is under way would otherwise add a token its revocation does not see.
SELECT g.id
FROM connector_grants g
JOIN oauth_refresh_tokens r ON r.grant_id = g.id
WHERE r.token_hash = $1
FOR NO KEY UPDATE OF g;

-- name: GetRefreshTokenForUpdate :one
SELECT r.token_hash, r.grant_id, r.family_id, r.expires_at, r.used_at, g.user_id, g.app_id, a.client_id,
       u.suspended_at
FROM oauth_refresh_tokens r
JOIN connector_grants g ON g.id = r.grant_id
JOIN oauth_apps a ON a.id = g.app_id
JOIN users u ON u.id = g.user_id
WHERE r.token_hash = $1
FOR UPDATE OF r;

-- name: UseRefreshToken :exec
UPDATE oauth_refresh_tokens SET used_at = now() WHERE token_hash = $1;

-- name: DeleteRefreshTokenFamily :exec
DELETE FROM oauth_refresh_tokens WHERE grant_id = $1 AND family_id = $2;

-- name: DeleteConnectorTokenFamily :exec
DELETE FROM tokens WHERE connector_grant_id = $1 AND connector_family_id = $2;

-- name: ConnectorGrantSignedIn :one
-- Whether a sign-in of the client is still valid.
SELECT EXISTS (SELECT 1 FROM oauth_refresh_tokens
               WHERE grant_id = $1 AND used_at IS NULL AND expires_at > now());

-- name: ListConnectorActivity :many
-- Tool calls and grant changes of a connection, newest first.
SELECT a.id, a.at, a.action, a.data
FROM audit_log a
WHERE a.target_type = 'connector_grant' AND a.target_id = sqlc.arg(grant_id)::text
  AND (sqlc.narg(before)::uuid IS NULL OR a.id < sqlc.narg(before)::uuid)
ORDER BY a.id DESC
LIMIT sqlc.arg(max_rows);

-- name: GetConnectorUsage :one
-- Tool calls of a connection since the audit id since_id (UUIDv7, so in
-- time order), and those after hour_ago that the hourly limit let through.
SELECT count(*) FILTER (WHERE a.at > sqlc.arg(hour_ago)::timestamptz
                          AND a.data ->> 'outcome' <> 'rate_limited')::bigint AS last_hour,
       count(*)::bigint AS total,
       count(*) FILTER (WHERE a.data ->> 'outcome' <> 'ok')::bigint AS failed
FROM audit_log a
WHERE a.target_type = 'connector_grant' AND a.target_id = sqlc.arg(grant_id)::text
  AND a.id > sqlc.arg(since_id)::uuid AND a.action = 'connector.tool';

-- name: DeleteExpiredRefreshTokens :execrows
DELETE FROM oauth_refresh_tokens WHERE expires_at < now();

-- name: ListNamespacesByIDs :many
SELECT id, name, kind FROM namespaces WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY name;

-- name: ListRepoNamesByIDs :many
SELECT r.id, n.name AS owner, r.name
FROM repos r
JOIN namespaces n ON n.id = r.owner_id
WHERE r.id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY n.name, r.name;
