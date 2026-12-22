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

-- Reports that overlapped also made more than one check run for a job. The
-- job points to one of them; the others stayed queued for ever, over the real
-- result, and held the pull requests that require it.
DELETE FROM check_runs c
USING check_suites s, actions_jobs j
WHERE s.id = c.suite_id AND s.app = 'Ervisio Actions' AND c.status <> 'completed'
  AND j.id::text = c.external_id AND j.check_run_id <> c.id;

-- The suites they kept open: the result of the latest run of each name, the
-- worst first as in internal/statuses.
UPDATE check_suites s SET status = 'completed', conclusion = r.conclusion, updated_at = now()
FROM (
    SELECT suite_id, (array_agg(conclusion ORDER BY array_position(ARRAY['action_required', 'startup_failure', 'failure',
        'timed_out', 'cancelled', 'stale', 'success', 'neutral', 'skipped'], conclusion)))[1] AS conclusion
    FROM (SELECT DISTINCT ON (suite_id, name) suite_id, status, conclusion
          FROM check_runs ORDER BY suite_id, name, created_at DESC, id DESC) l
    GROUP BY suite_id
    HAVING bool_and(status = 'completed')
) r
WHERE r.suite_id = s.id AND s.app = 'Ervisio Actions' AND s.status <> 'completed';
