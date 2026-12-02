-- Imports from other Git servers and external upstreams (internal/imports).

-- name: InsertImport :one
INSERT INTO imports (id, repo_id, repo_owner, repo_name, url, url_key, provider, credential_id,
    github_connection_id, mode, parent_repo_id, reparent_repo_id, link, include, lfs, source, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING *;

-- name: GetImport :one
SELECT * FROM imports WHERE id = $1;

-- name: GetImportByRepo :one
SELECT * FROM imports WHERE repo_id = $1;

-- name: ListImportsByCreator :many
-- The imports a user started, the most recent first.
SELECT * FROM imports
WHERE created_by = @created_by
ORDER BY created_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- name: SetImportStatus :exec
UPDATE imports
SET status = $2, last_error = $3,
    started_at = CASE WHEN $2::text = 'running' AND started_at IS NULL THEN now() ELSE started_at END,
    finished_at = CASE WHEN $2::text IN ('done', 'error', 'cancelled') THEN now() ELSE finished_at END
WHERE id = $1 AND status NOT IN ('done', 'cancelled');

-- name: SetImportStep :exec
UPDATE imports SET step = $2 WHERE id = $1;

-- name: AddImportNote :exec
UPDATE imports SET notes = array_append(notes, sqlc.arg(note)::text)
WHERE id = $1 AND NOT (sqlc.arg(note)::text = ANY (notes));

-- name: CancelImport :execrows
UPDATE imports SET status = 'cancelled', last_error = 'cancelled', finished_at = now()
WHERE id = $1 AND status IN ('pending', 'running');

-- name: SetRepoDefaultBranch :exec
UPDATE repos SET default_branch = $2, updated_at = now() WHERE id = $1;

-- name: FindReposByURLKey :many
-- Local repositories that came from, or follow, the remote with this key:
-- imported from it, linked to it (mirror, backup, sync) or with it as
-- upstream.
SELECT i.repo_id::uuid AS repo_id, 'imported'::text AS via FROM imports i
WHERE i.url_key = $1 AND i.repo_id IS NOT NULL AND i.status = 'done'
UNION ALL
SELECT l.repo_id, 'linked'::text FROM remote_links l WHERE l.url_key = $1
UNION ALL
SELECT u.repo_id, 'upstream'::text FROM repo_upstreams u WHERE u.url_key = $1
LIMIT 20;

-- name: FindGitHubRepos :many
-- Local repositories imported from, or linked to, a GitHub repository.
SELECT l.repo_id, 'linked'::text AS via
FROM github_sync_links l
JOIN github_connections c ON c.id = l.connection_id
WHERE lower(c.base_url) = lower(@base_url::text) AND lower(l.remote_owner) = lower(@remote_owner::text)
  AND lower(l.remote_name) = lower(@remote_name::text)
UNION ALL
SELECT i.repo_id, 'imported'::text
FROM github_imports i
LEFT JOIN github_connections c ON c.id = i.connection_id
WHERE (c.base_url IS NULL OR lower(c.base_url) = lower(@base_url::text))
  AND lower(i.remote_owner) = lower(@remote_owner::text) AND lower(i.remote_name) = lower(@remote_name::text)
LIMIT 20;

-- name: UpsertRepoUpstream :one
INSERT INTO repo_upstreams (repo_id, url, url_key, provider, credential_id, github_connection_id, auto_sync,
    interval_seconds, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (repo_id) DO UPDATE
SET url = EXCLUDED.url, url_key = EXCLUDED.url_key, provider = EXCLUDED.provider,
    credential_id = EXCLUDED.credential_id, github_connection_id = EXCLUDED.github_connection_id,
    auto_sync = EXCLUDED.auto_sync, interval_seconds = EXCLUDED.interval_seconds,
    status = CASE WHEN repo_upstreams.url_key = EXCLUDED.url_key THEN repo_upstreams.status ELSE 'pending' END,
    last_error = '', failures = 0, next_attempt_at = NULL, updated_at = now()
RETURNING *;

-- name: GetRepoUpstream :one
SELECT * FROM repo_upstreams WHERE repo_id = $1;

-- name: DeleteRepoUpstream :execrows
DELETE FROM repo_upstreams WHERE repo_id = $1;

-- name: FinishRepoUpstreamSync :exec
UPDATE repo_upstreams
SET status = $2, last_error = $3, failures = $4, next_attempt_at = $5, last_result = $6,
    last_sync_at = now(),
    last_success_at = CASE WHEN $3::text = '' THEN now() ELSE last_success_at END,
    updated_at = now()
WHERE repo_id = $1;

-- name: ListDueRepoUpstreams :many
-- Upstreams with automatic sync whose interval elapsed, not held by a
-- backoff, of hot repositories.
SELECT u.repo_id FROM repo_upstreams u
JOIN repos r ON r.id = u.repo_id
WHERE u.auto_sync AND r.storage_state = 'hot'
  AND (u.last_sync_at IS NULL OR u.last_sync_at <= now() - make_interval(secs => u.interval_seconds))
  AND (u.next_attempt_at IS NULL OR u.next_attempt_at <= now())
ORDER BY u.last_sync_at NULLS FIRST
LIMIT $1;

-- name: DetachRepoImports :exec
-- Frees a repository from its finished imports, before a new import into it.
UPDATE imports SET repo_id = NULL
WHERE repo_id = $1 AND status IN ('done', 'error', 'cancelled');

-- name: GetImportStateValue :one
-- The value an importer saved under key ('null' when none).
SELECT COALESCE(state -> sqlc.arg(key)::text, 'null'::jsonb)::jsonb AS value FROM imports WHERE id = @id;

-- name: SetImportStateValue :exec
UPDATE imports SET state = state || jsonb_build_object(sqlc.arg(key)::text, sqlc.arg(value)::jsonb)
WHERE id = @id;

-- name: SetImportProgress :exec
UPDATE imports SET progress = @progress WHERE id = @id;
