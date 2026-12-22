-- Refs state of the repositories (refs-state API, refs events) and the
-- peeled tags of old ref snapshots (cold ref advertisement).

-- name: BumpRepoRefs :one
-- Counts a committed ref update; returns what the refs event carries.
UPDATE repos r SET refs_seq = r.refs_seq + 1, refs_updated_at = now()
FROM namespaces n
WHERE r.id = sqlc.arg(id) AND n.id = r.owner_id
RETURNING r.refs_seq, r.refs_updated_at, n.name AS owner_name, r.name;

-- name: NotifyRefs :exec
SELECT pg_notify('erepo_refs', sqlc.arg(payload)::text);

-- name: ListenRefs :exec
-- The refs event streams of every instance wait on this channel.
LISTEN erepo_refs;

-- name: ListenLive :exec
-- Workflow runs, Todo lists and inboxes that changed (triggers of migration
-- 00722), for the same event streams.
LISTEN erepo_live;

-- name: GetRefsPeeled :one
SELECT peeled FROM git_refs_peeled WHERE repo_id = sqlc.arg(repo_id) AND seq = sqlc.arg(seq);

-- name: PutRefsPeeled :exec
INSERT INTO git_refs_peeled (repo_id, seq, peeled)
VALUES (sqlc.arg(repo_id), sqlc.arg(seq), sqlc.arg(peeled))
ON CONFLICT (repo_id) DO UPDATE SET seq = EXCLUDED.seq, peeled = EXCLUDED.peeled, created_at = now();

-- name: HasRefsPeeled :one
SELECT EXISTS (SELECT 1 FROM git_refs_peeled WHERE repo_id = sqlc.arg(repo_id) AND seq = sqlc.arg(seq))::boolean;
