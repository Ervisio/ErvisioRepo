-- name: GetSharedTodo :one
SELECT revision, categories, items FROM shared_todos
WHERE repo_id = sqlc.narg(repo_id)::uuid OR org_id = sqlc.narg(org_id)::uuid;

-- name: SaveSharedTodo :one
WITH replaced AS (
    UPDATE shared_todos
    SET revision = revision + 1, categories = sqlc.arg(categories), items = sqlc.arg(items)
    WHERE (repo_id = sqlc.narg(repo_id)::uuid OR org_id = sqlc.narg(org_id)::uuid)
      AND revision = sqlc.arg(expected_revision)::bigint
    RETURNING revision
), created AS (
    INSERT INTO shared_todos (repo_id, org_id, revision, categories, items)
    SELECT sqlc.narg(repo_id)::uuid, sqlc.narg(org_id)::uuid, 1, sqlc.arg(categories)::jsonb, sqlc.arg(items)::jsonb
    WHERE sqlc.arg(expected_revision)::bigint = 0
    ON CONFLICT (repo_id, org_id) DO NOTHING
    RETURNING revision
)
SELECT revision FROM replaced
UNION ALL
SELECT revision FROM created;

-- name: GetSharedTodoPreference :one
SELECT collapsed FROM shared_todo_preferences
WHERE (repo_id = sqlc.narg(repo_id)::uuid OR org_id = sqlc.narg(org_id)::uuid)
  AND user_id = sqlc.arg(user_id);

-- name: SaveSharedTodoPreference :exec
INSERT INTO shared_todo_preferences (repo_id, org_id, user_id, collapsed)
VALUES (sqlc.narg(repo_id), sqlc.narg(org_id), sqlc.arg(user_id), sqlc.arg(collapsed))
ON CONFLICT (repo_id, org_id, user_id) DO UPDATE SET collapsed = EXCLUDED.collapsed;

-- name: CountOpenSharedTodoItems :one
-- Items of one list that are not done yet.
SELECT count(*)::bigint FROM shared_todos t
CROSS JOIN LATERAL jsonb_array_elements(t.items) AS i(item)
WHERE (t.repo_id = sqlc.narg(repo_id)::uuid OR t.org_id = sqlc.narg(org_id)::uuid)
  AND NOT COALESCE((i.item->>'completed')::boolean, false);

-- name: ListSharedTodoItemsForUser :many
-- Items assigned to the user and unassigned items the user created, on every
-- list, with the list's categories and names. The caller checks access per
-- list before returning anything.
SELECT t.repo_id, t.org_id, t.categories, i.item::jsonb AS item, i.ord::bigint AS position,
       COALESCE(rn.name, onm.name, '')::text AS owner_name, COALESCE(r.name, '')::text AS repo_name
FROM shared_todos t
CROSS JOIN LATERAL jsonb_array_elements(t.items) WITH ORDINALITY AS i(item, ord)
LEFT JOIN repos r ON r.id = t.repo_id
LEFT JOIN namespaces rn ON rn.id = r.owner_id
LEFT JOIN namespaces onm ON onm.id = t.org_id
WHERE (t.items @> jsonb_build_array(jsonb_build_object('assigneeId', sqlc.arg(user_id)::text))
    OR t.items @> jsonb_build_array(jsonb_build_object('createdById', sqlc.arg(user_id)::text)))
  AND (i.item->>'assigneeId' = sqlc.arg(user_id)::text
    OR (i.item->>'createdById' = sqlc.arg(user_id)::text AND COALESCE(i.item->>'assigneeId', '') = ''));

-- name: ListTodoRepoPeople :many
-- Active users who can open the Todo list of a repository: the personal
-- owner, collaborators, members of teams granted on it and the members of the
-- owning organization who get at least read from their role or the base
-- permission. Mirrors authz.RepoPermission with private visibility.
SELECT u.id, n.name AS username, u.display_name, u.avatar_url
FROM users u
JOIN namespaces n ON n.id = u.id
WHERE u.suspended_at IS NULL AND n.kind = 'user' AND u.id IN (
    SELECT r.owner_id FROM repos r WHERE r.id = sqlc.arg(repo_id)
    UNION SELECT c.user_id FROM repo_collaborators c WHERE c.repo_id = sqlc.arg(repo_id)
    UNION SELECT tm.user_id FROM team_members tm JOIN team_repos tr ON tr.team_id = tm.team_id
        WHERE tr.repo_id = sqlc.arg(repo_id)
    UNION SELECT m.user_id FROM org_members m
        JOIN repos r ON r.owner_id = m.org_id
        JOIN orgs o ON o.id = m.org_id
        WHERE r.id = sqlc.arg(repo_id) AND (m.role IN ('owner', 'admin') OR o.base_permission <> 'none')
)
ORDER BY n.name_lower
LIMIT 1000;

-- name: ListTodoOrgPeople :many
-- Active members of an organization.
SELECT u.id, n.name AS username, u.display_name, u.avatar_url
FROM org_members m
JOIN users u ON u.id = m.user_id
JOIN namespaces n ON n.id = u.id
WHERE m.org_id = sqlc.arg(org_id) AND u.suspended_at IS NULL AND n.kind = 'user'
ORDER BY n.name_lower
LIMIT 1000;

-- name: ListTodoLinkedIssues :many
-- Title and state of the issues and pull requests a list links to.
SELECT i.number, i.kind, i.title, i.state, (p.merged_at IS NOT NULL)::boolean AS merged
FROM issues i
LEFT JOIN pull_requests p ON p.issue_id = i.id
WHERE i.repo_id = sqlc.arg(repo_id) AND i.number = ANY(sqlc.arg(numbers)::bigint[]);
