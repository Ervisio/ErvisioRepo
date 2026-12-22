-- Home dashboard and explore page. Listings filter repositories
-- through repo_readable(repo, viewer, all_repos, internal): all_repos =
-- instance admin; internal = the viewer is signed in and not restricted.

-- name: ListUserIssues :many
-- Issues and pull requests across the readable repositories. filter is
-- assigned, created, mentioned or review_requested; kind '' (any), issue or
-- pull; state '' (any), open or closed.
SELECT i.id, i.number, i.kind, i.title, i.state, i.comment_count, i.created_at, i.updated_at,
       n.name AS owner_name, r.name AS repo_name,
       COALESCE(an.name, '')::text AS author,
       (pr.merged_at IS NOT NULL)::boolean AS merged,
       COALESCE((SELECT jsonb_agg(jsonb_build_object('name', l.name, 'color', l.color) ORDER BY lower(l.name))
                 FROM issue_labels il JOIN labels l ON l.id = il.label_id
                 WHERE il.issue_id = i.id), '[]'::jsonb)::jsonb AS labels
FROM issues i
JOIN repos r ON r.id = i.repo_id
JOIN namespaces n ON n.id = r.owner_id
LEFT JOIN namespaces an ON an.id = i.author_id
LEFT JOIN pull_requests pr ON pr.issue_id = i.id
WHERE repo_readable(r.id, sqlc.arg(viewer)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
  AND (sqlc.arg(kind)::text = '' OR i.kind = sqlc.arg(kind)::text)
  AND (sqlc.arg(state)::text = '' OR i.state = sqlc.arg(state)::text)
  AND (CASE sqlc.arg(filter)::text
         WHEN 'created' THEN i.author_id = sqlc.arg(viewer)::uuid
         WHEN 'mentioned' THEN EXISTS (SELECT 1 FROM issue_references x
                WHERE x.source_issue_id = i.id AND x.target_kind = 'user' AND x.target_user_id = sqlc.arg(viewer)::uuid)
         WHEN 'review_requested' THEN EXISTS (SELECT 1 FROM pull_review_requests rq
                WHERE rq.pull_id = i.id AND rq.reviewer_id = sqlc.arg(viewer)::uuid)
         ELSE EXISTS (SELECT 1 FROM issue_assignees a WHERE a.issue_id = i.id AND a.user_id = sqlc.arg(viewer)::uuid)
       END)
ORDER BY i.updated_at DESC, i.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountUserIssues :one
SELECT count(*)
FROM issues i
JOIN repos r ON r.id = i.repo_id
WHERE repo_readable(r.id, sqlc.arg(viewer)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
  AND (sqlc.arg(kind)::text = '' OR i.kind = sqlc.arg(kind)::text)
  AND (sqlc.arg(state)::text = '' OR i.state = sqlc.arg(state)::text)
  AND (CASE sqlc.arg(filter)::text
         WHEN 'created' THEN i.author_id = sqlc.arg(viewer)::uuid
         WHEN 'mentioned' THEN EXISTS (SELECT 1 FROM issue_references x
                WHERE x.source_issue_id = i.id AND x.target_kind = 'user' AND x.target_user_id = sqlc.arg(viewer)::uuid)
         WHEN 'review_requested' THEN EXISTS (SELECT 1 FROM pull_review_requests rq
                WHERE rq.pull_id = i.id AND rq.reviewer_id = sqlc.arg(viewer)::uuid)
         ELSE EXISTS (SELECT 1 FROM issue_assignees a WHERE a.issue_id = i.id AND a.user_id = sqlc.arg(viewer)::uuid)
       END);

-- name: ListUserActionsRuns :many
-- Recent runs in repositories the viewer belongs to, which must also be readable.
-- status matches the run status or its conclusion ('' = any).
SELECT sqlc.embed(a), n.name AS owner_name, r.name AS repo_name
FROM actions_runs a
JOIN repos r ON r.id = a.repo_id
JOIN namespaces n ON n.id = r.owner_id
WHERE repo_readable(r.id, sqlc.arg(viewer)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
  AND (r.owner_id = sqlc.arg(viewer)::uuid
       OR EXISTS (SELECT 1 FROM repo_collaborators c WHERE c.repo_id = r.id AND c.user_id = sqlc.arg(viewer)::uuid)
       OR EXISTS (SELECT 1 FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
                  WHERE tr.repo_id = r.id AND tm.user_id = sqlc.arg(viewer)::uuid)
       OR EXISTS (SELECT 1 FROM org_members m JOIN orgs o ON o.id = m.org_id
                  WHERE m.org_id = r.owner_id AND m.user_id = sqlc.arg(viewer)::uuid
                    AND (m.role IN ('owner', 'admin') OR (m.role = 'member' AND o.base_permission <> 'none'))))
  AND (sqlc.arg(status)::text = '' OR a.status = sqlc.arg(status)::text OR a.conclusion = sqlc.arg(status)::text)
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListLatestActionsRuns :many
-- The newest run of each repository that was neither cancelled nor skipped.
-- The caller has checked that the viewer can read the repositories.
SELECT a.repo_id, a.id, a.run_number, a.workflow_name, a.title, a.status, a.conclusion, a.created_at, a.updated_at
FROM unnest(sqlc.arg(repo_ids)::uuid[]) AS q (repo_id)
CROSS JOIN LATERAL (
    SELECT x.* FROM actions_runs x
    WHERE x.repo_id = q.repo_id AND x.conclusion NOT IN ('cancelled', 'skipped')
    ORDER BY x.created_at DESC, x.id DESC
    LIMIT 1
) a;

-- name: CountUserActionsRuns :one
SELECT count(*)
FROM actions_runs a
JOIN repos r ON r.id = a.repo_id
WHERE repo_readable(a.repo_id, sqlc.arg(viewer)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
  AND (r.owner_id = sqlc.arg(viewer)::uuid
       OR EXISTS (SELECT 1 FROM repo_collaborators c WHERE c.repo_id = r.id AND c.user_id = sqlc.arg(viewer)::uuid)
       OR EXISTS (SELECT 1 FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
                  WHERE tr.repo_id = r.id AND tm.user_id = sqlc.arg(viewer)::uuid)
       OR EXISTS (SELECT 1 FROM org_members m JOIN orgs o ON o.id = m.org_id
                  WHERE m.org_id = r.owner_id AND m.user_id = sqlc.arg(viewer)::uuid
                    AND (m.role IN ('owner', 'admin') OR (m.role = 'member' AND o.base_permission <> 'none'))))
  AND (sqlc.arg(status)::text = '' OR a.status = sqlc.arg(status)::text OR a.conclusion = sqlc.arg(status)::text);

-- name: InsertActivityEvent :exec
INSERT INTO activity_events (id, repo_id, actor_id, kind, action, number, title, created_at)
VALUES (@id, @repo_id, @actor_id, @kind, @action, @number, @title, @created_at)
ON CONFLICT (id) DO NOTHING;

-- name: ListUserActivity :many
-- Newest first events of the readable repositories.
SELECT e.id, e.kind, e.action, e.number, e.title, e.created_at,
       n.name AS owner_name, r.name AS repo_name,
       COALESCE(an.name, '')::text AS actor
FROM activity_events e
JOIN repos r ON r.id = e.repo_id
JOIN namespaces n ON n.id = r.owner_id
LEFT JOIN namespaces an ON an.id = e.actor_id
WHERE repo_readable(r.id, sqlc.arg(viewer)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
ORDER BY e.created_at DESC, e.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ExploreRepos :many
-- Public repositories, optionally filtered by a lower-cased name or
-- description fragment (LIKE metacharacters escaped). sort is updated, name
-- or stars.
SELECT sqlc.embed(r), n.name AS owner_name, n.kind AS owner_kind
FROM repos r
JOIN namespaces n ON n.id = r.owner_id
WHERE r.visibility = 'public'
  AND (sqlc.arg(pattern)::text = ''
       OR r.name_lower LIKE '%' || sqlc.arg(pattern)::text || '%' ESCAPE '\'
       OR lower(r.description) LIKE '%' || sqlc.arg(pattern)::text || '%' ESCAPE '\')
ORDER BY
  CASE WHEN sqlc.arg(sort)::text = 'name' THEN n.name_lower || '/' || r.name_lower END ASC,
  CASE WHEN sqlc.arg(sort)::text = 'stars' THEN r.stars_count END DESC,
  r.updated_at DESC, r.id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountExploreRepos :one
SELECT count(*)
FROM repos r
WHERE r.visibility = 'public'
  AND (sqlc.arg(pattern)::text = ''
       OR r.name_lower LIKE '%' || sqlc.arg(pattern)::text || '%' ESCAPE '\'
       OR lower(r.description) LIKE '%' || sqlc.arg(pattern)::text || '%' ESCAPE '\');

-- name: ListUserPins :many
-- Pinned repositories the user can still read, in order.
SELECT sqlc.embed(r), n.name AS owner_name, n.kind AS owner_kind
FROM user_pinned_repos p
JOIN repos r ON r.id = p.repo_id
JOIN namespaces n ON n.id = r.owner_id
WHERE p.user_id = sqlc.arg(user_id)::uuid
  AND repo_readable(r.id, sqlc.arg(user_id)::uuid, sqlc.arg(all_repos)::boolean, sqlc.arg(internal)::boolean)
ORDER BY p.position, p.created_at;

-- name: CountUserPins :one
SELECT count(*) FROM user_pinned_repos WHERE user_id = $1;

-- name: PinRepo :exec
-- Appends the repository after the last pin; a repeated pin changes nothing.
INSERT INTO user_pinned_repos (user_id, repo_id, position)
VALUES (@user_id, @repo_id, COALESCE((SELECT max(position) + 1 FROM user_pinned_repos WHERE user_id = @user_id), 0))
ON CONFLICT (user_id, repo_id) DO NOTHING;

-- name: UnpinRepo :exec
DELETE FROM user_pinned_repos WHERE user_id = $1 AND repo_id = $2;

-- name: GetUserPreferences :one
SELECT * FROM user_preferences WHERE user_id = $1;

-- name: UpsertUserPreferences :one
-- A NULL argument keeps the value (the default of the column for a new row),
-- so two tabs that change different preferences do not undo each other.
INSERT INTO user_preferences AS p (user_id, theme, accent, density, width, sidebar_nav, sidebar_reading, split_view, single_keys)
VALUES (@user_id, COALESCE(sqlc.narg(theme)::text, 'system'), COALESCE(sqlc.narg(accent)::text, 'blue'),
        COALESCE(sqlc.narg(density)::text, 'comfortable'), COALESCE(sqlc.narg(width)::text, 'centered'),
        COALESCE(sqlc.narg(sidebar_nav)::text, 'open'), COALESCE(sqlc.narg(sidebar_reading)::text, 'auto'),
        COALESCE(sqlc.narg(split_view)::boolean, false), COALESCE(sqlc.narg(single_keys)::boolean, true))
ON CONFLICT (user_id) DO UPDATE SET
    theme = COALESCE(sqlc.narg(theme)::text, p.theme),
    accent = COALESCE(sqlc.narg(accent)::text, p.accent),
    density = COALESCE(sqlc.narg(density)::text, p.density),
    width = COALESCE(sqlc.narg(width)::text, p.width),
    sidebar_nav = COALESCE(sqlc.narg(sidebar_nav)::text, p.sidebar_nav),
    sidebar_reading = COALESCE(sqlc.narg(sidebar_reading)::text, p.sidebar_reading),
    split_view = COALESCE(sqlc.narg(split_view)::boolean, p.split_view),
    single_keys = COALESCE(sqlc.narg(single_keys)::boolean, p.single_keys),
    updated_at = now()
RETURNING *;

-- name: LockUserPins :exec
-- Serializes the pin limit check of one user within a transaction.
SELECT pg_advisory_xact_lock(hashtext('pins:' || sqlc.arg(user_key)::text));
