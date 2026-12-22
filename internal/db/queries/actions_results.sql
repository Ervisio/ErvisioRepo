-- name: GetActionsResultsJob :one
-- The job a runtime token was issued for, with what cache scoping needs.
SELECT j.id AS job_id, j.run_id, j.repo_id, j.attempt, j.status AS job_status, r.ref, r.event,
       coalesce(r.event_payload -> 'pull_request' -> 'base' ->> 'ref', '')::text AS base_ref,
       p.default_branch
FROM actions_jobs j
JOIN actions_runs r ON r.id = j.run_id
JOIN repos p ON p.id = j.repo_id
WHERE j.id = @job_id AND j.run_id = @run_id AND j.repo_id = @repo_id;

-- ---- cache ----

-- name: ReserveActionsCache :one
-- Reserves a cache entry. An existing entry is taken over only when it is
-- an upload abandoned before stale_before; otherwise no row comes back.
INSERT INTO actions_caches (repo_id, scope, key, version, run_id)
VALUES (@repo_id, @scope, @key, @version, @run_id)
ON CONFLICT (repo_id, scope, key, version) DO UPDATE
SET run_id = EXCLUDED.run_id, created_at = now(), last_used_at = now(), size = 0, storage_key = ''
WHERE NOT actions_caches.complete AND actions_caches.created_at < @stale_before
RETURNING *;

-- name: GetActionsCache :one
SELECT * FROM actions_caches WHERE id = @id;

-- name: GetActionsCacheByKey :one
SELECT * FROM actions_caches
WHERE repo_id = @repo_id AND scope = @scope AND key = @key AND version = @version;

-- name: CompleteActionsCache :one
UPDATE actions_caches
SET complete = true, size = @size, storage_key = @storage_key, completed_at = now(), last_used_at = now()
WHERE id = @id AND NOT complete
RETURNING *;

-- name: FindActionsCache :one
-- The newest complete entry of a scope whose key matches pattern (LIKE,
-- already escaped by the caller).
SELECT * FROM actions_caches
WHERE repo_id = @repo_id AND scope = @scope AND version = @version AND complete AND key LIKE @pattern
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: TouchActionsCache :exec
UPDATE actions_caches SET last_used_at = now() WHERE id = @id;

-- name: ListActionsCacheReposOver :many
-- Repositories whose complete cache entries exceed max_size bytes.
SELECT repo_id, sum(size)::bigint AS total FROM actions_caches
WHERE complete
GROUP BY repo_id
HAVING sum(size) > @max_size::bigint;

-- name: ListActionsCachesLRU :many
SELECT * FROM actions_caches
WHERE repo_id = @repo_id AND complete
ORDER BY last_used_at, id
LIMIT @lim;

-- name: ListExpiredActionsCaches :many
-- Complete entries unused since used_before and uploads abandoned before
-- stale_before.
SELECT * FROM actions_caches
WHERE (complete AND last_used_at < @used_before) OR (NOT complete AND created_at < @stale_before)
ORDER BY id
LIMIT @lim;

-- name: DeleteActionsCache :exec
DELETE FROM actions_caches WHERE id = @id;

-- name: ListRepoActionsCaches :many
-- A page of the complete entries of a repository. key_pattern (ILIKE,
-- escaped by the caller) and scope filter when set; sort is size,
-- created or last_used.
SELECT * FROM actions_caches
WHERE repo_id = @repo_id AND complete
  AND (sqlc.narg(key_pattern)::text IS NULL OR key ILIKE sqlc.narg(key_pattern))
  AND (sqlc.narg(scope)::text IS NULL OR scope = sqlc.narg(scope))
ORDER BY
  CASE WHEN @sort::text = 'size' AND @ascending::boolean THEN size END ASC,
  CASE WHEN @sort::text = 'size' AND NOT @ascending::boolean THEN size END DESC,
  CASE WHEN @sort::text = 'created' AND @ascending::boolean THEN created_at END ASC,
  CASE WHEN @sort::text = 'created' AND NOT @ascending::boolean THEN created_at END DESC,
  CASE WHEN @ascending::boolean THEN last_used_at END ASC,
  CASE WHEN NOT @ascending::boolean THEN last_used_at END DESC,
  id DESC
OFFSET @off LIMIT @lim;

-- name: CountRepoActionsCaches :one
-- Count and bytes of the complete entries ListRepoActionsCaches selects.
SELECT count(*)::bigint AS entries, COALESCE(sum(size), 0)::bigint AS bytes
FROM actions_caches
WHERE repo_id = @repo_id AND complete
  AND (sqlc.narg(key_pattern)::text IS NULL OR key ILIKE sqlc.narg(key_pattern))
  AND (sqlc.narg(scope)::text IS NULL OR scope = sqlc.narg(scope));

-- name: ListRepoActionsCacheScopes :many
-- The refs that hold complete entries of a repository.
SELECT scope FROM actions_caches
WHERE repo_id = @repo_id AND complete
GROUP BY scope
ORDER BY scope
LIMIT 200;

-- name: ListRepoActionsCachesForDelete :many
-- A batch of the complete entries of a repository with exactly key and
-- scope, each only when set.
SELECT * FROM actions_caches
WHERE repo_id = @repo_id AND complete
  AND (sqlc.narg(key)::text IS NULL OR key = sqlc.narg(key))
  AND (sqlc.narg(scope)::text IS NULL OR scope = sqlc.narg(scope))
ORDER BY id
LIMIT @lim;

-- ---- artifacts ----

-- name: CreateActionsArtifact :one
-- Creates an artifact of a run attempt, or restarts an upload not finalized
-- yet or left by a job that was lost and runs again. Any other finalized
-- artifact of the same name returns no row.
INSERT INTO actions_artifacts (repo_id, run_id, attempt, job_id, name, mime_type, expires_at)
VALUES (@repo_id, @run_id, @attempt, @job_id, @name, @mime_type, @expires_at)
ON CONFLICT (run_id, name, attempt) DO UPDATE
SET job_id = EXCLUDED.job_id, mime_type = EXCLUDED.mime_type, expires_at = EXCLUDED.expires_at,
    size = 0, digest = '', storage_key = '', finalized = false, finalized_at = NULL, created_at = now()
WHERE NOT actions_artifacts.finalized
   OR EXISTS (SELECT 1 FROM actions_jobs j WHERE j.id = actions_artifacts.job_id AND j.superseded)
RETURNING *;

-- name: GetActionsArtifact :one
SELECT * FROM actions_artifacts WHERE id = @id;

-- name: GetActionsArtifactByName :one
SELECT * FROM actions_artifacts WHERE run_id = @run_id AND name = @name AND attempt = @attempt;

-- name: GetNewestActionsArtifactByName :one
-- What a job of an attempt downloads: the artifact of that attempt, else the
-- one of the closest earlier attempt.
SELECT * FROM actions_artifacts
WHERE run_id = @run_id AND name = @name AND attempt <= @attempt AND finalized AND expires_at > now()
ORDER BY attempt DESC
LIMIT 1;

-- name: SetActionsArtifactBlob :one
UPDATE actions_artifacts SET storage_key = @storage_key, size = @size, digest = @digest
WHERE id = @id AND NOT finalized
RETURNING *;

-- name: FinalizeActionsArtifact :one
UPDATE actions_artifacts SET finalized = true, finalized_at = now()
WHERE id = @id AND NOT finalized AND storage_key <> ''
RETURNING *;

-- name: ListActionsArtifacts :many
-- The artifacts a job of an attempt sees: the newest of each name up to it.
SELECT DISTINCT ON (name) * FROM actions_artifacts
WHERE run_id = @run_id AND attempt <= @attempt AND finalized AND expires_at > now()
  AND (sqlc.narg('name')::text IS NULL OR name = sqlc.narg('name'))
  AND (sqlc.narg('id')::bigint IS NULL OR id = sqlc.narg('id'))
ORDER BY name, attempt DESC;

-- name: ListRunActionsArtifacts :many
-- The artifacts of a run as of an attempt, the newest of each name, and
-- whether the run is tied to a release (see ListUnreleasedActionsArtifacts).
SELECT DISTINCT ON (a.name) sqlc.embed(a),
    (r.event = 'release' OR r.ref LIKE 'refs/tags/%'
     OR EXISTS (SELECT 1 FROM releases rel WHERE rel.repo_id = r.repo_id AND rel.commit_sha = r.sha))::boolean AS released
FROM actions_artifacts a
JOIN actions_runs r ON r.id = a.run_id
WHERE a.repo_id = @repo_id AND a.run_id = @run_id AND a.attempt <= @attempt AND a.finalized
ORDER BY a.name, a.attempt DESC;

-- name: ListRepoActionsArtifacts :many
-- Finalized artifacts of a repository, newest first (/api/v3 listings). For
-- one run, an artifact uploaded again by a later attempt shows once.
SELECT a.* FROM actions_artifacts a
WHERE a.repo_id = @repo_id AND a.finalized
  AND (sqlc.narg('run_id')::uuid IS NULL OR (a.run_id = sqlc.narg('run_id')::uuid AND NOT EXISTS (
      SELECT 1 FROM actions_artifacts n
      WHERE n.run_id = a.run_id AND n.name = a.name AND n.finalized AND n.attempt > a.attempt)))
  AND (sqlc.narg('name')::text IS NULL OR a.name = sqlc.narg('name')::text)
ORDER BY a.id DESC
LIMIT @lim OFFSET @off;

-- name: CountRepoActionsArtifacts :one
SELECT count(*) FROM actions_artifacts a
WHERE a.repo_id = @repo_id AND a.finalized
  AND (sqlc.narg('run_id')::uuid IS NULL OR (a.run_id = sqlc.narg('run_id')::uuid AND NOT EXISTS (
      SELECT 1 FROM actions_artifacts n
      WHERE n.run_id = a.run_id AND n.name = a.name AND n.finalized AND n.attempt > a.attempt)))
  AND (sqlc.narg('name')::text IS NULL OR a.name = sqlc.narg('name')::text);

-- name: DeleteActionsArtifact :exec
DELETE FROM actions_artifacts WHERE id = @id;

-- name: ListExpiredActionsArtifacts :many
-- Expired artifacts and uploads not finalized before stale_before.
SELECT * FROM actions_artifacts
WHERE expires_at < now() OR (NOT finalized AND created_at < @stale_before)
ORDER BY id
LIMIT @lim;

-- name: ListUnreleasedActionsArtifacts :many
-- Finalized artifacts created before created_before whose run is not tied
-- to a release: not triggered by one, not on a tag, and no release points at
-- its commit.
SELECT a.* FROM actions_artifacts a
JOIN actions_runs r ON r.id = a.run_id
WHERE a.finalized AND a.created_at < @created_before
  AND r.event <> 'release' AND r.ref NOT LIKE 'refs/tags/%'
  AND NOT EXISTS (SELECT 1 FROM releases rel WHERE rel.repo_id = r.repo_id AND rel.commit_sha = r.sha)
ORDER BY a.id
LIMIT @lim;

-- ---- upload parts ----

-- name: UpsertActionsUploadPart :exec
INSERT INTO actions_upload_parts (owner, block, size, storage_key)
VALUES (@owner, @block, @size, @storage_key)
ON CONFLICT (owner, block) DO UPDATE SET size = EXCLUDED.size, storage_key = EXCLUDED.storage_key,
    created_at = now();

-- name: ListActionsUploadParts :many
SELECT * FROM actions_upload_parts WHERE owner = @owner ORDER BY seq;

-- name: DeleteActionsUploadParts :exec
DELETE FROM actions_upload_parts WHERE owner = @owner;

-- name: ListStaleActionsUploadOwners :many
SELECT DISTINCT owner FROM actions_upload_parts WHERE created_at < @before LIMIT @lim;
