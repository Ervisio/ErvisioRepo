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
       (SELECT count(DISTINCT g.user_id) FROM connector_grants g WHERE g.app_id = a.id)::bigint AS users,
       (SELECT count(*) FROM connector_grants g WHERE g.app_id = a.id)::bigint AS connections
FROM oauth_apps a
WHERE a.kind = 'connector'
ORDER BY a.last_used_at DESC NULLS LAST, a.created_at DESC;

-- name: GetConnectorClientID :one
SELECT client_id FROM oauth_apps WHERE id = $1;

-- name: DeleteConnectorClient :one
DELETE FROM oauth_apps WHERE client_id = $1 AND kind = 'connector' RETURNING id, name;

-- name: DeleteStaleConnectorClients :execrows
-- Clients registered before `before` and never used by any grant.
DELETE FROM oauth_apps a
WHERE a.kind = 'connector' AND a.last_used_at IS NULL AND a.created_at < sqlc.arg(before)
  AND NOT EXISTS (SELECT 1 FROM connector_grants g WHERE g.app_id = a.id);

-- name: LastConnectorGrantOfApp :one
-- The connection of the user with the app that was used last.
SELECT id FROM connector_grants
WHERE app_id = $1 AND user_id = $2
ORDER BY last_used_at DESC NULLS LAST, updated_at DESC
LIMIT 1;

-- name: CountConnectorGrantsOfApp :one
SELECT count(*) FROM connector_grants WHERE app_id = $1 AND user_id = $2;

-- name: GetConnectorGrantForUpdate :one
SELECT * FROM connector_grants WHERE id = sqlc.arg(grant_id) AND user_id = sqlc.arg(user_id) FOR UPDATE;

-- name: InsertConnectorGrant :exec
INSERT INTO connector_grants (id, user_id, app_id, name, permissions, repo_selection, repo_ids, owner_ids, destructive,
                              git_access, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: GetConnectorGrantAuth :one
-- The grant behind a connector token, with its client.
SELECT g.id, g.user_id, g.app_id, g.name, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.git_access, g.expires_at, a.client_id
FROM connector_grants g
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.id = $1;

-- name: TouchConnectorGrant :exec
UPDATE connector_grants SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: ListUserConnectorGrants :many
-- reconnect_needed: no sign-in of the client is valid any more.
SELECT g.id, g.user_id, g.app_id, g.name, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.git_access, g.expires_at, g.created_at, g.updated_at, g.last_used_at,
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
SELECT g.id, g.user_id, g.app_id, g.name, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.git_access, g.expires_at, g.created_at, g.updated_at, g.last_used_at,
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
SET name = sqlc.arg(name), permissions = sqlc.arg(permissions), repo_selection = sqlc.arg(repo_selection),
    repo_ids = sqlc.arg(repo_ids), owner_ids = sqlc.arg(owner_ids), destructive = sqlc.arg(destructive),
    git_access = sqlc.arg(git_access), expires_at = sqlc.narg(expires_at), updated_at = now()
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

-- name: DeleteExpiredConnectorGrants :execrows
-- Connections that expired before `before`: nobody renewed them.
DELETE FROM connector_grants WHERE expires_at < sqlc.arg(before);

-- ---- temporary Git credentials ----

-- name: InsertGitCredential :exec
INSERT INTO connector_git_credentials (id, grant_id, family_id, repo_id, token_hash, write, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ConnectorSignInStands :one
-- Whether a sign-in of a connection was not revoked.
SELECT EXISTS (SELECT 1 FROM tokens WHERE connector_grant_id = $1 AND connector_family_id = $2);

-- name: CountGitCredentials :one
SELECT count(*) FROM connector_git_credentials WHERE grant_id = $1 AND expires_at > now();

-- name: GetGitCredential :one
-- A credential with the connection, the account and the repository behind it.
SELECT c.id, c.grant_id, c.repo_id, c.write, c.expires_at,
       g.app_id, g.name AS grant_name, g.permissions, g.repo_selection, g.repo_ids, g.owner_ids, g.destructive,
       g.git_access, g.expires_at AS grant_expires_at,
       a.client_id, r.owner_id, u.id AS user_id, n.name AS username, u.role, u.suspended_at
FROM connector_git_credentials c
JOIN connector_grants g ON g.id = c.grant_id
JOIN oauth_apps a ON a.id = g.app_id
JOIN repos r ON r.id = c.repo_id
JOIN users u ON u.id = g.user_id
JOIN namespaces n ON n.id = u.id
WHERE c.token_hash = $1;

-- name: GitCredentialStands :one
-- Whether a credential a push started with was not revoked meanwhile: a
-- change of what its connection may do deletes it.
SELECT EXISTS (SELECT 1 FROM connector_git_credentials c
               JOIN connector_grants g ON g.id = c.grant_id
               JOIN users u ON u.id = g.user_id
               WHERE c.id = $1 AND (g.expires_at IS NULL OR g.expires_at > now()) AND u.suspended_at IS NULL);

-- name: TouchGitCredential :exec
UPDATE connector_git_credentials SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: DeleteGitCredentialsOfGrant :exec
DELETE FROM connector_git_credentials WHERE grant_id = $1;

-- name: DeleteGitCredentialsOfFamily :exec
DELETE FROM connector_git_credentials WHERE grant_id = $1 AND family_id = $2;

-- name: DeleteExpiredGitCredentials :execrows
-- Kept for a day after their expiry, to say so instead of "unknown".
DELETE FROM connector_git_credentials WHERE expires_at < now() - interval '1 day';

-- name: InsertConnectorWorkflowCommits :exec
INSERT INTO connector_workflow_commits (grant_id, commit_sha)
SELECT sqlc.arg(grant_id), unnest(sqlc.arg(commits)::text[])
ON CONFLICT DO NOTHING;

-- name: ConnectorWroteCommit :one
-- Whether the connection wrote one of the commits.
SELECT EXISTS (SELECT 1 FROM connector_workflow_commits
               WHERE grant_id = sqlc.arg(grant_id) AND commit_sha = ANY(sqlc.arg(commits)::text[]));

-- ---- requests for more access ----

-- name: LockConnectorGrant :exec
SELECT id FROM connector_grants WHERE id = $1 FOR NO KEY UPDATE;

-- name: InsertAccessRequest :one
INSERT INTO connector_access_requests (id, grant_id, permissions, repos, destructive, git_access, reason, tool, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListRecentAccessRequests :many
-- The requests of a connection that are pending, or were denied after denied_after.
SELECT * FROM connector_access_requests
WHERE grant_id = sqlc.arg(grant_id)
  AND (decided_at IS NULL AND expires_at > now() OR NOT approved AND decided_at > sqlc.arg(denied_after)::timestamptz)
ORDER BY created_at DESC;

-- name: ListUserAccessRequests :many
SELECT q.*, g.name AS grant_name, a.client_id, a.name AS client_name, a.homepage_url, a.logo_url, a.callback_urls,
       a.created_at AS client_created_at
FROM connector_access_requests q
JOIN connector_grants g ON g.id = q.grant_id
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.user_id = $1 AND q.decided_at IS NULL AND q.expires_at > now()
ORDER BY q.created_at DESC;

-- name: GetUserAccessRequest :one
SELECT q.*, g.name AS grant_name, a.client_id, a.name AS client_name, a.homepage_url, a.logo_url, a.callback_urls,
       a.created_at AS client_created_at
FROM connector_access_requests q
JOIN connector_grants g ON g.id = q.grant_id
JOIN oauth_apps a ON a.id = g.app_id
WHERE g.user_id = $1 AND q.id = sqlc.arg(request_id);

-- name: DecideAccessRequest :execrows
UPDATE connector_access_requests SET decided_at = now(), approved = sqlc.arg(approved)
WHERE id = sqlc.arg(request_id) AND decided_at IS NULL AND expires_at > now();

-- name: DeleteOldAccessRequests :execrows
DELETE FROM connector_access_requests WHERE expires_at < now() - interval '7 days';
