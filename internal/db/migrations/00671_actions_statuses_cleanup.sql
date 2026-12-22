-- +goose Up
-- Ervisio Actions wrote a "Run #N is in_progress" commit status every few
-- seconds, up to the limit of 1000 per context, after which the final state
-- was refused. Keep the newest of each identical pending status, and ask for
-- a report of the finished runs whose commit still says pending.
DELETE FROM commit_statuses s
USING (
    SELECT id, row_number() OVER (PARTITION BY repo_id, sha, context, description, target_url
                                  ORDER BY created_at DESC, id DESC) AS n
    FROM commit_statuses
    WHERE state = 'pending' AND description LIKE 'Run #% is %' AND target_url LIKE '%/actions/runs/%'
) d
WHERE s.id = d.id AND d.n > 1;

UPDATE actions_runs r SET report_due_at = now() - interval '1 hour'
FROM (
    SELECT DISTINCT ON (repo_id, sha, context) repo_id, state,
           substring(target_url FROM '/actions/runs/([0-9a-f-]{36})$') AS run_id
    FROM commit_statuses
    ORDER BY repo_id, sha, context, created_at DESC, id DESC
) s
WHERE s.state = 'pending' AND s.run_id = r.id::text AND s.repo_id = r.repo_id AND r.status = 'completed';
