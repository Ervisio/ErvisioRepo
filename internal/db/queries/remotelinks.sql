-- Mirror, backup and sync links to any Git remote (internal/ghsync engine).

-- name: UpsertRemoteLink :one
INSERT INTO remote_links (id, repo_id, url, url_key, provider, credential_id, mode, prune, trust_remote,
    interval_seconds, enabled, run_actions, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (repo_id) DO UPDATE
SET url = EXCLUDED.url, url_key = EXCLUDED.url_key, provider = EXCLUDED.provider,
    credential_id = EXCLUDED.credential_id, mode = EXCLUDED.mode, prune = EXCLUDED.prune,
    trust_remote = EXCLUDED.trust_remote, interval_seconds = EXCLUDED.interval_seconds,
    enabled = EXCLUDED.enabled, run_actions = EXCLUDED.run_actions,
    status = 'pending', last_error = '', failures = 0, next_attempt_at = NULL, updated_at = now()
RETURNING *;

-- name: GetRemoteLinkByRepo :one
SELECT * FROM remote_links WHERE repo_id = $1;

-- name: DeleteRemoteLinkByRepo :execrows
DELETE FROM remote_links WHERE repo_id = $1;

-- name: ResetRemoteLinkRefs :exec
DELETE FROM remote_link_refs WHERE link_id = $1;

-- name: ListDueRemoteLinks :many
SELECT l.* FROM remote_links l
JOIN repos r ON r.id = l.repo_id
WHERE l.enabled AND r.storage_state = 'hot'
  AND (l.last_run_at IS NULL OR l.last_run_at <= now() - make_interval(secs => l.interval_seconds))
  AND (l.next_attempt_at IS NULL OR l.next_attempt_at <= now())
ORDER BY l.last_run_at NULLS FIRST
LIMIT $1;

-- name: ListRemoteBackupLinks :many
SELECT l.* FROM remote_links l
JOIN repos r ON r.id = l.repo_id
WHERE l.enabled AND l.mode IN ('backup', 'sync') AND r.storage_state = 'hot'
ORDER BY l.id
LIMIT $1 OFFSET $2;

-- name: FinishRemoteLinkRun :exec
UPDATE remote_links
SET status = $2, last_error = $3, failures = $4, next_attempt_at = $5, last_run_at = now(),
    last_success_at = CASE WHEN $3::text = '' THEN now() ELSE last_success_at END,
    lfs_skipped = $6, updated_at = now()
WHERE id = $1;

-- name: ListRemoteLinkRefs :many
SELECT * FROM remote_link_refs WHERE link_id = $1 ORDER BY ref;

-- name: GetRemoteLinkRef :one
SELECT * FROM remote_link_refs WHERE link_id = $1 AND ref = $2;

-- name: UpsertRemoteLinkRef :exec
INSERT INTO remote_link_refs (link_id, ref, local_sha, remote_sha, status, last_error, retries, conflict_sha, resolution)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (link_id, ref) DO UPDATE
SET local_sha = EXCLUDED.local_sha, remote_sha = EXCLUDED.remote_sha, status = EXCLUDED.status,
    last_error = EXCLUDED.last_error, retries = EXCLUDED.retries, conflict_sha = EXCLUDED.conflict_sha,
    resolution = EXCLUDED.resolution, updated_at = now();

-- name: DeleteRemoteLinkRef :exec
DELETE FROM remote_link_refs WHERE link_id = $1 AND ref = $2;

-- name: GetSyncLinkModeByRepo :one
-- The kind (github or remote) and mode of the enabled link of a
-- repository (hook path).
SELECT 'github'::text AS kind, mode FROM github_sync_links g WHERE g.repo_id = $1 AND g.enabled
UNION ALL
SELECT 'remote'::text, mode FROM remote_links r WHERE r.repo_id = $1 AND r.enabled
LIMIT 1;

-- name: RepoLinkKind :one
-- The kind of link a repository has, enabled or not: github, remote or ''.
SELECT COALESCE(
    (SELECT 'github'::text FROM github_sync_links g WHERE g.repo_id = $1),
    (SELECT 'remote'::text FROM remote_links r WHERE r.repo_id = $1),
    '')::text AS kind;
