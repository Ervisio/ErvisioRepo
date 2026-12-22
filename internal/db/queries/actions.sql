-- Ervisio Actions (internal/actions, PLAN §6).

-- ---- runners ----

-- name: InsertActionsRunner :one
INSERT INTO actions_runners (id, name, scope, owner_id, repo_id, labels, raw_labels, version, ephemeral,
    credential_hash, online, last_seen_at, created_by, job_id)
VALUES (@id, @name, @scope, @owner_id, @repo_id, @labels, @raw_labels, @version, @ephemeral,
    @credential_hash, true, now(), @created_by, sqlc.narg('job_id'))
RETURNING *;

-- name: GetActionsRunner :one
SELECT * FROM actions_runners WHERE id = @id;

-- name: GetActionsRunnerByCredential :one
SELECT * FROM actions_runners WHERE credential_hash = @credential_hash;

-- name: DeclareActionsRunner :one
UPDATE actions_runners
SET version = @version, labels = @labels, raw_labels = @raw_labels, capacity = @capacity, self_update = @self_update,
    online = true, last_seen_at = now(), updated_at = now()
WHERE id = @id
RETURNING *;

-- name: RequestActionsRunnerUpdate :one
UPDATE actions_runners
SET update_version = @version, update_requested_at = now(), update_error = '', update_failed_version = '',
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: SetActionsRunnerPinned :one
-- A pinned runner is left out of the automatic updates.
UPDATE actions_runners SET update_pinned = @pinned, updated_at = now() WHERE id = @id RETURNING *;

-- name: ClearActionsRunnerUpdate :exec
-- The runner reports the target version: the update is done.
UPDATE actions_runners
SET update_version = '', update_requested_at = NULL, update_error = '', update_failed_version = ''
WHERE id = @id AND update_version = @version;

-- name: FailActionsRunnerUpdate :exec
-- The runner could not update to the pending version.
UPDATE actions_runners
SET update_version = '', update_requested_at = NULL, update_error = @error, update_failed_version = @version
WHERE id = @id AND update_version = @version;

-- name: SetActionsRunnerCapacity :exec
UPDATE actions_runners SET capacity = @capacity WHERE id = @id AND capacity <> @capacity;

-- name: SetActionsRunnerMetrics :exec
-- auto_labels are derived from the report (size-*, gpu, kvm).
UPDATE actions_runners SET metrics = @metrics, metrics_at = now(), auto_labels = @auto_labels WHERE id = @id;

-- name: SetActionsRunnerCustomLabels :one
UPDATE actions_runners SET custom_labels = @custom_labels, updated_at = now() WHERE id = @id RETURNING *;

-- name: SetActionsRunnerPaused :one
UPDATE actions_runners SET paused = @paused, updated_at = now() WHERE id = @id RETURNING *;

-- name: SetActionsRunnerWake :one
UPDATE actions_runners
SET wake_enabled = @enabled, wake_url = @url, wake_header = @header, wake_token = @token,
    wake_cooldown = @cooldown, wake_next_at = NULL, wake_error = '', updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ClaimActionsRunnerWakes :many
-- Takes the on-demand runners to start now: enabled, not paused, not seen
-- since seen_before and needed by a queued job in their scope. A job that
-- an online runner could also take only counts once it waited past
-- busy_before. The claim holds the runner for hold seconds so that one
-- server process calls it.
UPDATE actions_runners rn
SET wake_next_at = now() + make_interval(secs => @hold::int)
WHERE rn.wake_enabled AND NOT rn.paused AND rn.wake_url <> ''
  AND (NOT rn.online OR rn.last_seen_at IS NULL OR rn.last_seen_at < @seen_before)
  AND (rn.wake_next_at IS NULL OR rn.wake_next_at <= now())
  AND EXISTS (
      SELECT 1 FROM actions_jobs j
      JOIN repos r ON r.id = j.repo_id
      WHERE j.status = 'queued'
        AND j.runs_on <@ rn.match_labels
        AND (rn.scope = 'instance'
             OR (rn.scope = 'org' AND r.owner_id = rn.owner_id)
             OR (rn.scope = 'repo' AND j.repo_id = rn.repo_id))
        AND (j.updated_at < @busy_before OR NOT EXISTS (
            SELECT 1 FROM actions_runners o
            WHERE o.id <> rn.id AND o.online AND NOT o.paused AND o.last_seen_at >= @seen_before
              AND j.runs_on <@ o.match_labels
              AND (o.scope = 'instance'
                   OR (o.scope = 'org' AND r.owner_id = o.owner_id)
                   OR (o.scope = 'repo' AND j.repo_id = o.repo_id))))
  )
RETURNING rn.*;

-- name: HoldActionsRunnerWake :one
-- Claims one runner for a manual start, whatever its queue.
UPDATE actions_runners SET wake_next_at = now() + make_interval(secs => @hold::int)
WHERE id = @id AND wake_url <> ''
RETURNING *;

-- name: RecordActionsRunnerWake :one
UPDATE actions_runners
SET last_wake_at = now(), wake_status = @status, wake_error = @error,
    wake_next_at = now() + make_interval(secs => @retry_after::int)
WHERE id = @id
RETURNING *;

-- name: TouchActionsRunner :exec
UPDATE actions_runners SET online = true, last_seen_at = now() WHERE id = @id;

-- name: ListActionsRunners :many
-- The runners registered at one scope (owner_id and repo_id are NULL when
-- not part of the scope).
SELECT * FROM actions_runners
WHERE scope = @scope
  AND owner_id IS NOT DISTINCT FROM sqlc.narg('owner_id')::uuid
  AND repo_id IS NOT DISTINCT FROM sqlc.narg('repo_id')::uuid
ORDER BY name, id;

-- name: ListActionsRunnersForRepo :many
-- Every runner that can take jobs of a repository.
SELECT * FROM actions_runners
WHERE scope = 'instance' OR (scope = 'org' AND owner_id = @owner_id) OR (scope = 'repo' AND repo_id = @repo_id)
ORDER BY scope, name, id;

-- name: DeleteActionsRunner :execrows
DELETE FROM actions_runners WHERE id = @id;

-- name: MarkStaleActionsRunnersOffline :many
UPDATE actions_runners SET online = false
WHERE online AND (last_seen_at IS NULL OR last_seen_at < @before)
RETURNING id;

-- name: ActionsRunnerHasJobs :one
SELECT EXISTS (SELECT 1 FROM actions_jobs WHERE runner_id = @runner_id::uuid);

-- name: DeleteUsedEphemeralActionsRunners :execrows
-- Ephemeral runners whose single job ended and that went quiet.
DELETE FROM actions_runners rn
WHERE rn.ephemeral AND (rn.last_seen_at IS NULL OR rn.last_seen_at < @before)
  AND EXISTS (SELECT 1 FROM actions_jobs j WHERE j.runner_id = rn.id)
  AND NOT EXISTS (SELECT 1 FROM actions_jobs j WHERE j.runner_id = rn.id AND j.status = 'in_progress');

-- name: DeleteUnusedBoundActionsRunners :execrows
-- Runners started for one job (AWS CodeBuild) that never took it and went
-- quiet: the job went to another runner or the build ended early.
DELETE FROM actions_runners rn
WHERE rn.job_id IS NOT NULL AND (rn.last_seen_at IS NULL OR rn.last_seen_at < @before)
  AND NOT EXISTS (SELECT 1 FROM actions_jobs j WHERE j.runner_id = rn.id);

-- name: GetActionsNamespaceName :one
SELECT name FROM namespaces WHERE id = @id;

-- ---- registration tokens ----

-- name: InsertActionsRegistrationToken :one
INSERT INTO actions_registration_tokens (id, token_hash, scope, owner_id, repo_id, created_by, expires_at, single_use,
    job_id)
VALUES (@id, @token_hash, @scope, @owner_id, @repo_id, @created_by, @expires_at, @single_use, sqlc.narg('job_id'))
RETURNING *;

-- name: DeleteActionsRegistrationToken :execrows
DELETE FROM actions_registration_tokens WHERE id = @id;

-- name: GetActionsRegistrationToken :one
SELECT * FROM actions_registration_tokens WHERE token_hash = @token_hash AND expires_at > now();

-- name: DeleteExpiredActionsRegistrationTokens :exec
DELETE FROM actions_registration_tokens WHERE expires_at <= now();

-- ---- runner device registration ----

-- name: InsertActionsRunnerDevice :exec
INSERT INTO actions_runner_devices (id, device_code_hash, user_code, hostname, os, arch, cpus, memory_bytes, docker,
    version, name, labels, capacity, request_ip, interval_seconds, expires_at)
VALUES (@id, @device_code_hash, @user_code, @hostname, @os, @arch, @cpus, @memory_bytes, @docker,
    @version, @name, @labels, @capacity, @request_ip, @interval_seconds, @expires_at);

-- name: GetActionsRunnerDeviceByHashForUpdate :one
SELECT * FROM actions_runner_devices WHERE device_code_hash = @device_code_hash FOR UPDATE;

-- name: GetPendingActionsRunnerDevice :one
SELECT * FROM actions_runner_devices WHERE user_code = @user_code AND status = 'pending' AND expires_at > now();

-- name: GetPendingActionsRunnerDeviceForUpdate :one
SELECT * FROM actions_runner_devices WHERE user_code = @user_code AND status = 'pending' AND expires_at > now()
FOR UPDATE;

-- name: DecideActionsRunnerDevice :exec
UPDATE actions_runner_devices
SET status = @status, scope = sqlc.narg('scope'), owner_id = sqlc.narg('owner_id'), repo_id = sqlc.narg('repo_id'),
    name = @name, labels = @labels, capacity = @capacity, decided_by = @decided_by
WHERE id = @id;

-- name: SetActionsRunnerDevicePoll :exec
UPDATE actions_runner_devices SET last_poll_at = @polled_at, interval_seconds = @interval_seconds WHERE id = @id;

-- name: ConsumeActionsRunnerDevice :exec
UPDATE actions_runner_devices SET status = 'consumed' WHERE id = @id;

-- name: DeleteExpiredActionsRunnerDevices :exec
DELETE FROM actions_runner_devices WHERE expires_at <= @before;

-- ---- runs ----

-- name: NextActionsRunNumber :one
INSERT INTO actions_run_numbers (repo_id, workflow_path, last) VALUES (@repo_id, @workflow_path, 1)
ON CONFLICT (repo_id, workflow_path) DO UPDATE SET last = actions_run_numbers.last + 1
RETURNING last;

-- name: InsertActionsRun :one
INSERT INTO actions_runs (id, repo_id, workflow_path, workflow_name, workflow, event, event_action, ref, sha, title,
    run_number, status, actor_id, trigger_actor_id, event_payload, concurrency_group, concurrency_cancel,
    head_repo_id, fork, needs_approval, system_actor, event_key, error, error_line)
VALUES (@id, @repo_id, @workflow_path, @workflow_name, @workflow, @event, @event_action, @ref, @sha, @title,
    @run_number, @status, @actor_id, @trigger_actor_id, @event_payload, @concurrency_group, @concurrency_cancel,
    @head_repo_id, @fork, @needs_approval, @system_actor, @event_key, @error, @error_line)
RETURNING *;

-- name: GetActionsRunByEventKey :one
-- The run an event occurrence already started for a workflow.
SELECT id FROM actions_runs
WHERE repo_id = @repo_id AND workflow_path = @workflow_path AND event_key = @event_key;

-- name: MarkActionsRunReport :execrows
-- Asks for a report of the run; no row changes while one is already due.
UPDATE actions_runs SET report_due_at = now() WHERE id = @id AND report_due_at IS NULL;

-- name: TakeActionsRunReport :exec
-- The report starts: later changes ask for another one.
UPDATE actions_runs SET report_due_at = NULL WHERE id = @id AND report_due_at IS NOT NULL;

-- name: SetActionsRunReported :exec
UPDATE actions_runs SET reported = @reported WHERE id = @id;

-- name: ListActionsRunsReportDue :many
-- Reports asked for before the cutoff that never ran (a lost queue job).
SELECT id FROM actions_runs WHERE report_due_at < @before ORDER BY report_due_at LIMIT 200;

-- name: GetActionsRun :one
SELECT * FROM actions_runs WHERE id = @id;

-- name: GetActionsRunForUpdate :one
SELECT * FROM actions_runs WHERE id = @id FOR UPDATE;

-- name: ListActionsRuns :many
-- Runs of a repository, newest first, optionally filtered.
SELECT * FROM actions_runs
WHERE repo_id = @repo_id
  AND (@workflow_path::text = '' OR workflow_path = @workflow_path::text)
  AND (@event::text = '' OR event = @event::text)
  AND (@status::text = '' OR status = @status::text OR conclusion = @status::text)
  AND (@ref::text = '' OR ref = @ref::text)
  AND (@sha::text = '' OR sha = @sha::text)
ORDER BY created_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- name: CountActionsRuns :one
SELECT count(*) FROM actions_runs
WHERE repo_id = @repo_id
  AND (@workflow_path::text = '' OR workflow_path = @workflow_path::text)
  AND (@event::text = '' OR event = @event::text)
  AND (@status::text = '' OR status = @status::text OR conclusion = @status::text)
  AND (@ref::text = '' OR ref = @ref::text)
  AND (@sha::text = '' OR sha = @sha::text)
  AND (@query::text = '' OR strpos(lower(title), lower(@query::text)) > 0
       OR strpos(lower(workflow_name), lower(@query::text)) > 0
       OR strpos(lower(regexp_replace(ref, '^refs/[a-z]+/', '')), lower(@query::text)) > 0
       OR starts_with(sha, lower(@query::text)) OR '#' || run_number = @query::text)
  AND (@actor::text = '' OR lower(system_actor) = lower(@actor::text)
       OR actor_id = (SELECT n.id FROM namespaces n WHERE n.name_lower = lower(@actor::text)))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR created_at >= sqlc.narg('created_from')::timestamptz)
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR created_at < sqlc.narg('created_to')::timestamptz);

-- name: ListActionsWorkflows :many
-- The workflow files that ever ran in a repository, with their last name.
SELECT DISTINCT ON (workflow_path) workflow_path, workflow_name, created_at
FROM actions_runs WHERE repo_id = @repo_id
ORDER BY workflow_path, created_at DESC;

-- name: LatestActionsRun :one
-- The latest completed run of a workflow on a ref (status badges).
SELECT * FROM actions_runs
WHERE repo_id = @repo_id AND workflow_path = @workflow_path AND ref = @ref AND status = 'completed'
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: SetActionsRunStatus :exec
UPDATE actions_runs
SET status = @status, conclusion = @conclusion,
    started_at = CASE WHEN @status::text = 'in_progress' THEN COALESCE(started_at, now()) ELSE started_at END,
    completed_at = CASE WHEN @status::text = 'completed' THEN now() ELSE NULL END,
    updated_at = now()
WHERE id = @id;

-- name: StartActionsRunAttempt :exec
-- A re-run: the run goes back to queued under a new attempt, or waits for
-- its concurrency group like a new run.
UPDATE actions_runs
SET attempt = @attempt, status = CASE WHEN concurrency_group = '' THEN 'queued' ELSE 'pending' END, conclusion = '', started_at = NULL, completed_at = NULL,
    error = '', error_line = 0, trigger_actor_id = @trigger_actor_id, updated_at = now()
WHERE id = @id;

-- name: ApproveActionsRun :exec
UPDATE actions_runs SET needs_approval = false, approved_by = @approved_by, updated_at = now() WHERE id = @id;

-- name: ListActiveActionsRunsInGroup :many
-- Runs of a concurrency group that are not completed, oldest first.
SELECT * FROM actions_runs
WHERE repo_id = @repo_id AND concurrency_group = @concurrency_group AND status <> 'completed' AND id <> @id
ORDER BY created_at, id;

-- name: ListStuckActionsRuns :many
-- Runs not completed and not touched since before: the sweeper advances
-- them again in case an event was lost.
SELECT id FROM actions_runs WHERE status <> 'completed' AND updated_at < @before ORDER BY updated_at LIMIT 100;

-- name: TouchActionsRun :exec
UPDATE actions_runs SET updated_at = now() WHERE id = @id;

-- ---- jobs ----

-- name: InsertActionsJob :one
INSERT INTO actions_jobs (id, run_id, repo_id, attempt, job_key, name, needs, matrix, payload, if_expr, runs_on,
    timeout_minutes, permissions, inputs, environment, status, conclusion, concurrency_group, concurrency_cancel,
    fail_fast, max_parallel, outputs, log_length, log_key, started_at, completed_at, queued_at, wait_reason, template)
VALUES (@id, @run_id, @repo_id, @attempt, @job_key, @name, @needs, @matrix, @payload, @if_expr, @runs_on,
    @timeout_minutes, @permissions, @inputs, @environment, @status, @conclusion, @concurrency_group,
    @concurrency_cancel, @fail_fast, @max_parallel, @outputs, @log_length, @log_key, @started_at, @completed_at,
    @queued_at, @wait_reason, @template)
RETURNING *;

-- name: GetActionsJob :one
SELECT * FROM actions_jobs WHERE id = @id;

-- name: GetActionsJobForUpdate :one
SELECT * FROM actions_jobs WHERE id = @id FOR UPDATE;

-- name: ListActionsJobs :many
-- The jobs of an attempt, without the ones a retry replaced.
SELECT * FROM actions_jobs WHERE run_id = @run_id AND attempt = @attempt AND NOT superseded ORDER BY created_at, id;

-- name: ListActionsJobsForUpdate :many
SELECT * FROM actions_jobs WHERE run_id = @run_id AND attempt = @attempt AND NOT superseded
ORDER BY created_at, id FOR UPDATE;

-- name: QueueActionsJob :exec
-- A waiting job becomes available to runners.
UPDATE actions_jobs SET status = 'queued', wait_reason = '', wait_job_id = NULL, updated_at = now()
WHERE id = @id AND status <> 'completed';

-- name: SetActionsJobWait :exec
-- Why a waiting job waits; updated_at is left alone.
UPDATE actions_jobs SET wait_reason = @wait_reason, wait_job_id = @wait_job_id WHERE id = @id;

-- name: CompleteActionsJob :exec
-- The job ends: its token stops working at once.
UPDATE actions_jobs
SET status = 'completed', conclusion = @conclusion, completed_at = now(), updated_at = now(),
    token_expires_at = CASE WHEN token_hash IS NULL THEN NULL ELSE now() END
WHERE id = @id AND status <> 'completed';

-- name: ClaimActionsJob :one
-- Takes the oldest queued job a runner can run: every runs-on label among
-- the runner labels (match_labels), the repository inside the runner scope and the matrix
-- max-parallel not reached. A runner started for one job (job_id) takes
-- only that one. The runner that lost a job leaves its retry to the others
-- for a minute. A runner without the build cache of the repository leaves a
-- job, for warm_wait after it was queued, to an idle runner that has it.
WITH candidate AS (
    SELECT j.id FROM actions_jobs j
    JOIN repos r ON r.id = j.repo_id
    WHERE j.status = 'queued'
      AND (sqlc.narg('job_id')::uuid IS NULL OR j.id = sqlc.narg('job_id')::uuid)
      AND j.runs_on <@ @labels::text[]
      AND (@scope::text = 'instance'
           OR (@scope::text = 'org' AND r.owner_id = @owner_id::uuid)
           OR (@scope::text = 'repo' AND j.repo_id = @repo_id::uuid))
      AND (j.max_parallel = 0 OR (
          SELECT count(*) FROM actions_jobs s
          WHERE s.run_id = j.run_id AND s.attempt = j.attempt AND s.job_key = j.job_key AND s.status = 'in_progress'
      ) < j.max_parallel)
      AND (j.retry_of IS NULL OR j.queued_at < now() - interval '1 minute' OR NOT EXISTS (
          SELECT 1 FROM actions_jobs l WHERE l.id = j.retry_of AND l.runner_id = @runner_id))
      AND (j.updated_at < now() - @warm_wait::interval OR sqlc.narg('job_id')::uuid IS NOT NULL
           OR EXISTS (SELECT 1 FROM actions_build_caches c WHERE c.repo_id = j.repo_id AND c.runner_id = @runner_id AND c.deleted_at IS NULL)
           OR NOT EXISTS (
               SELECT 1 FROM actions_build_caches c JOIN actions_runners w ON w.id = c.runner_id
               WHERE c.repo_id = j.repo_id AND c.deleted_at IS NULL AND w.id IS DISTINCT FROM @runner_id
                 AND w.online AND w.last_seen_at > now() - interval '45 seconds' AND NOT w.paused AND w.update_version = ''
                 AND w.job_id IS NULL AND NOT w.ephemeral AND j.runs_on <@ w.match_labels
                 AND (SELECT count(*) FROM actions_jobs b WHERE b.runner_id = w.id AND b.status = 'in_progress') < GREATEST(w.capacity, 1)))
    ORDER BY j.created_at, j.id
    LIMIT 1
    FOR UPDATE OF j SKIP LOCKED
)
UPDATE actions_jobs j
SET status = 'in_progress', runner_id = @runner_id, label = COALESCE(j.runs_on[1], ''), started_at = now(),
    last_update_at = now(), updated_at = now(), token_hash = @token_hash,
    token_expires_at = now() + make_interval(mins => j.timeout_minutes + 30)
FROM candidate
WHERE j.id = candidate.id
RETURNING j.*;

-- name: ReadyActionsJob :execrows
-- A blocked job whose needs are met becomes concrete: the evaluated
-- matrix combination, runs-on, environment and the single-job payload.
UPDATE actions_jobs
SET status = @status, name = @name, matrix = @matrix, template = COALESCE(template, payload), payload = @payload,
    runs_on = @runs_on, environment = @environment, concurrency_group = @concurrency_group,
    concurrency_cancel = @concurrency_cancel, timeout_minutes = @timeout_minutes, fail_fast = @fail_fast,
    max_parallel = @max_parallel, inputs = @inputs, wait_reason = @wait_reason, queued_at = now(), updated_at = now()
WHERE id = @id AND status = 'blocked';

-- name: RequestActionsJobCancel :exec
UPDATE actions_jobs SET cancel_requested = true, updated_at = now() WHERE id = @id AND status <> 'completed';

-- name: ListActionsJobsToCancel :many
-- Of the jobs a runner reports as running, the ones it must stop.
SELECT id FROM actions_jobs
WHERE id = ANY(@ids::uuid[]) AND (runner_id IS DISTINCT FROM @runner_id OR cancel_requested OR status = 'completed');

-- name: MergeActionsJobOutputs :one
-- Adds outputs; the first value of each key is kept.
UPDATE actions_jobs SET outputs = @outputs::jsonb || outputs, last_update_at = now(), updated_at = now()
WHERE id = @id
RETURNING outputs;

-- name: TouchActionsJob :exec
UPDATE actions_jobs SET last_update_at = now() WHERE id = @id;

-- name: TouchRunningActionsJobs :exec
-- The jobs a runner reports as running are alive, the ones it really has. A
-- cancelled one has to report by itself, or it would never end on a runner
-- that cannot stop it. The rows are locked in the order the others lock them,
-- or the two could wait for each other.
UPDATE actions_jobs SET last_update_at = now()
WHERE id IN (
    SELECT j.id FROM actions_jobs j
    WHERE j.id = ANY(@ids::uuid[]) AND j.runner_id = @runner_id AND j.status = 'in_progress' AND NOT j.cancel_requested
    ORDER BY j.created_at, j.id
    FOR UPDATE);

-- name: SetActionsJobBuildCache :exec
UPDATE actions_jobs SET build_cache = @build_cache WHERE id = @id;

-- name: SetActionsJobLogLength :exec
UPDATE actions_jobs SET log_length = @log_length, last_update_at = now() WHERE id = @id;

-- name: SetActionsJobLogKey :exec
UPDATE actions_jobs SET log_key = @log_key WHERE id = @id;

-- name: SetActionsJobReported :exec
-- The check run of a job and the state last written to it.
UPDATE actions_jobs SET check_run_id = @check_run_id, reported = @reported WHERE id = @id;

-- name: ApproveActionsJob :exec
UPDATE actions_jobs SET approved_by = @approved_by, approved_at = now(), updated_at = now() WHERE id = @id;

-- name: GetActionsJobByToken :one
-- The running job of a job token, with what the token principal needs.
SELECT j.id, j.run_id, j.repo_id, j.permissions, j.token_expires_at, r.actor_id, r.trigger_actor_id, r.fork,
    COALESCE(n.name, '')::text AS actor_name
FROM actions_jobs j
JOIN actions_runs r ON r.id = j.run_id
LEFT JOIN namespaces n ON n.id = COALESCE(r.trigger_actor_id, r.actor_id)
WHERE j.token_hash = @token_hash AND j.status = 'in_progress' AND j.token_expires_at > now();

-- name: ListVanishedActionsJobs :many
-- Running jobs whose runner is gone, or that nobody reported as running
-- since before.
SELECT j.id, j.run_id, (rn.id IS NULL)::boolean AS runner_deleted, COALESCE(rn.name, '')::text AS runner_name
FROM actions_jobs j
LEFT JOIN actions_runners rn ON rn.id = j.runner_id
WHERE j.status = 'in_progress' AND (rn.id IS NULL OR COALESCE(j.last_update_at, j.started_at) < @before)
LIMIT 200;

-- name: ListActionsJobHolders :many
-- The jobs other jobs wait for, with their run.
SELECT j.id, j.name, j.status, j.run_id, r.run_number, r.workflow_name
FROM actions_jobs j
JOIN actions_runs r ON r.id = j.run_id
WHERE j.id = ANY(@ids::uuid[]);

-- name: CountActionsJobsAhead :one
-- Queued jobs older than a job that one of the given runners would take
-- before it.
SELECT count(*) FROM actions_jobs o
JOIN repos r ON r.id = o.repo_id
WHERE o.status = 'queued' AND (o.created_at, o.id) < (@created_at::timestamptz, @id::uuid)
  AND EXISTS (
      SELECT 1 FROM actions_runners rn
      WHERE rn.id = ANY(@runner_ids::uuid[]) AND o.runs_on <@ rn.match_labels
        AND (rn.scope = 'instance'
             OR (rn.scope = 'org' AND r.owner_id = rn.owner_id)
             OR (rn.scope = 'repo' AND o.repo_id = rn.repo_id)));

-- name: ListForgottenActionsJobs :many
-- Jobs a runner took before the cutoff, does not list as running and has not
-- reported since: their assignment or their result was lost.
SELECT id FROM actions_jobs
WHERE runner_id = @runner_id::uuid AND status = 'in_progress' AND started_at < @before
  AND (last_update_at IS NULL OR last_update_at < @before)
  AND NOT (id = ANY(@running::uuid[]));

-- name: RetryActionsJob :one
-- Queues again a job its runner lost, as a new row that takes the place of
-- the lost one: same position in the queue, same check run.
INSERT INTO actions_jobs (id, run_id, repo_id, attempt, job_key, name, needs, matrix, payload, if_expr, runs_on,
    timeout_minutes, permissions, inputs, environment, status, concurrency_group, concurrency_cancel, fail_fast,
    max_parallel, check_run_id, created_at, queued_at, template, retry_of)
SELECT @new_id::uuid, o.run_id, o.repo_id, o.attempt, o.job_key, o.name, o.needs, o.matrix, o.payload, o.if_expr,
    o.runs_on, o.timeout_minutes, o.permissions, o.inputs, o.environment, 'queued', o.concurrency_group,
    o.concurrency_cancel, o.fail_fast, o.max_parallel, o.check_run_id, o.created_at, now(), o.template, o.id
FROM actions_jobs o WHERE o.id = @id::uuid
RETURNING *;

-- name: SupersedeActionsJob :exec
-- The lost job no longer counts for its run; its log stays readable.
UPDATE actions_jobs
SET status = 'completed', conclusion = 'failure', superseded = true, check_run_id = NULL, completed_at = now(),
    updated_at = now(), token_expires_at = CASE WHEN token_hash IS NULL THEN NULL ELSE now() END
WHERE id = @id;

-- name: CarryActionsJob :exec
-- A finished job goes along into a partial re-run: same outcome, outputs
-- and check run, log and steps read from the original.
INSERT INTO actions_jobs (id, run_id, repo_id, attempt, job_key, name, needs, matrix, payload, if_expr, runs_on,
    timeout_minutes, permissions, inputs, environment, status, conclusion, concurrency_group, concurrency_cancel,
    fail_fast, max_parallel, runner_id, label, outputs, log_length, check_run_id, reported, approved_by, approved_at,
    queued_at, started_at, completed_at, template, log_expired_at, build_cache, origin_job_id)
SELECT @new_id::uuid, o.run_id, o.repo_id, @attempt::int, o.job_key, o.name, o.needs, o.matrix, o.payload, o.if_expr,
    o.runs_on, o.timeout_minutes, o.permissions, o.inputs, o.environment, 'completed', o.conclusion,
    o.concurrency_group, o.concurrency_cancel, o.fail_fast, o.max_parallel, o.runner_id, o.label, o.outputs,
    o.log_length, o.check_run_id, o.reported, o.approved_by, o.approved_at, o.queued_at, o.started_at,
    o.completed_at, o.template, o.log_expired_at, o.build_cache, COALESCE(o.origin_job_id, o.id)
FROM actions_jobs o WHERE o.id = @id::uuid;

-- name: RepeatActionsJob :exec
-- A job of the last attempt runs again as it was evaluated then. A
-- deployment has to be approved again.
INSERT INTO actions_jobs (id, run_id, repo_id, attempt, job_key, name, needs, matrix, payload, if_expr, runs_on,
    timeout_minutes, permissions, inputs, environment, status, concurrency_group, concurrency_cancel, fail_fast,
    max_parallel, queued_at, template, wait_reason)
SELECT @new_id::uuid, o.run_id, o.repo_id, @attempt::int, o.job_key, o.name, o.needs, o.matrix, o.payload, o.if_expr,
    o.runs_on, o.timeout_minutes, o.permissions, o.inputs, o.environment, @status::text, o.concurrency_group,
    o.concurrency_cancel, o.fail_fast, o.max_parallel, now(), o.template,
    CASE WHEN o.max_parallel > 0 AND @status::text = 'waiting' THEN 'max_parallel' ELSE '' END
FROM actions_jobs o WHERE o.id = @id::uuid;

-- name: ListQueueExpiredActionsJobs :many
-- Jobs that waited for a runner since before the cutoff.
SELECT id, run_id, runs_on FROM actions_jobs
WHERE status = 'queued' AND updated_at < @before
ORDER BY created_at, id
LIMIT 200;

-- name: GetActionsRunnerVersionByJobToken :one
-- Version reported by the runner of the job a job token belongs to.
SELECT rn.version FROM actions_jobs j
JOIN actions_runners rn ON rn.id = j.runner_id
WHERE j.token_hash = @token_hash;

-- name: ListTimedOutActionsJobs :many
SELECT id, run_id FROM actions_jobs
WHERE status = 'in_progress' AND started_at + make_interval(mins => timeout_minutes) < now()
LIMIT 200;

-- name: ListUnarchivedActionsJobs :many
-- Completed jobs whose log is still in Postgres.
SELECT j.id FROM actions_jobs j
WHERE j.status = 'completed' AND j.log_key = '' AND j.completed_at < @before
  AND EXISTS (SELECT 1 FROM actions_log_rows l WHERE l.job_id = j.id)
LIMIT 100;

-- name: UpsertActionsStepSummary :exec
-- Stores the summary of a step unless the job has more than max_bytes of
-- them already.
INSERT INTO actions_step_summaries (job_id, idx, content)
SELECT @job_id::uuid, @idx::int, @content::text
WHERE octet_length(@content::text) + (
    SELECT COALESCE(sum(octet_length(o.content)), 0) FROM actions_step_summaries o
    WHERE o.job_id = @job_id::uuid AND o.idx <> @idx::int) <= @max_bytes::bigint
ON CONFLICT (job_id, idx) DO UPDATE SET content = EXCLUDED.content, updated_at = now();

-- name: ListActionsStepSummaries :many
-- The summaries of the jobs, in the order of job_ids. Past max_bytes in all
-- they come without their content (fits is false).
SELECT t.job_id, t.idx, t.fits, (CASE WHEN t.fits THEN t.content ELSE '' END)::text AS content,
       COALESCE(st.name, '')::text AS step_name
FROM (
    SELECT s.job_id, s.idx, s.content, array_position(@job_ids::uuid[], s.job_id) AS pos,
           (sum(octet_length(s.content)) OVER (ORDER BY array_position(@job_ids::uuid[], s.job_id), s.idx)
               <= @max_bytes::bigint)::boolean AS fits
    FROM actions_step_summaries s
    WHERE s.job_id = ANY(@job_ids::uuid[])
) t
LEFT JOIN actions_steps st ON st.job_id = t.job_id AND st.idx = t.idx
ORDER BY t.pos, t.idx;

-- name: DeleteActionsStepSummaries :exec
DELETE FROM actions_step_summaries WHERE job_id = @job_id;

-- name: ListUnreleasedActionsJobLogs :many
-- Completed jobs with a log, finished before completed_before, of runs not
-- tied to a release (same rule as ListUnreleasedActionsArtifacts).
SELECT j.id, j.log_key FROM actions_jobs j
JOIN actions_runs r ON r.id = j.run_id
WHERE j.status = 'completed' AND j.log_expired_at IS NULL AND j.completed_at < @completed_before
  AND (j.log_key <> '' OR j.log_length > 0)
  AND r.event <> 'release' AND r.ref NOT LIKE 'refs/tags/%'
  AND NOT EXISTS (SELECT 1 FROM releases rel WHERE rel.repo_id = r.repo_id AND rel.commit_sha = r.sha)
ORDER BY j.completed_at
LIMIT @lim;

-- name: ExpireActionsJobLog :exec
UPDATE actions_jobs SET log_key = '', log_length = 0, log_expired_at = now() WHERE id = @id;

-- name: ListActiveActionsJobsInGroup :many
-- Jobs of a concurrency group that hold or wait for it.
SELECT * FROM actions_jobs
WHERE repo_id = @repo_id AND concurrency_group = @concurrency_group AND status IN ('waiting', 'queued', 'in_progress')
  AND id <> @id
ORDER BY created_at, id;

-- name: ListWaitingActionsJobsInGroup :many
-- A job held by max-parallel joins its group only when its turn comes.
SELECT id, run_id FROM actions_jobs
WHERE repo_id = @repo_id AND concurrency_group = @concurrency_group AND status = 'waiting'
  AND wait_reason <> 'max_parallel'
ORDER BY created_at, id;

-- name: ListRunningActionsJobsOfRunners :many
-- The jobs running on a set of runners, with their run, oldest first.
SELECT j.id, j.runner_id, j.name, j.run_id, j.repo_id, j.started_at, r.run_number, r.workflow_name
FROM actions_jobs j
JOIN actions_runs r ON r.id = j.run_id
WHERE j.runner_id = ANY(@runner_ids::uuid[]) AND j.status = 'in_progress'
ORDER BY j.started_at, j.id;

-- ---- steps ----

-- name: UpsertActionsStep :exec
INSERT INTO actions_steps (job_id, idx, name, status, conclusion, log_index, log_length, started_at, completed_at)
VALUES (@job_id, @idx, @name, @status, @conclusion, @log_index, @log_length, @started_at, @completed_at)
ON CONFLICT (job_id, idx) DO UPDATE
SET name = EXCLUDED.name, status = EXCLUDED.status, conclusion = EXCLUDED.conclusion,
    log_index = EXCLUDED.log_index, log_length = EXCLUDED.log_length,
    started_at = EXCLUDED.started_at, completed_at = EXCLUDED.completed_at;

-- name: ListActionsSteps :many
SELECT * FROM actions_steps WHERE job_id = @job_id ORDER BY idx;

-- name: CompleteOpenActionsSteps :exec
-- Steps left open when a job ends are closed with the job.
UPDATE actions_steps
SET status = 'completed', conclusion = CASE WHEN status = 'queued' THEN 'skipped' ELSE @conclusion END,
    completed_at = COALESCE(completed_at, now())
WHERE job_id = @job_id AND status <> 'completed';

-- ---- logs ----

-- name: InsertActionsLogRows :exec
INSERT INTO actions_log_rows (job_id, idx, at, content)
SELECT @job_id::uuid, unnest(@idxs::bigint[]), unnest(@ats::timestamptz[]), unnest(@contents::text[])
ON CONFLICT (job_id, idx) DO NOTHING;

-- name: ListActionsLogRows :many
SELECT idx, at, content FROM actions_log_rows
WHERE job_id = @job_id AND idx >= @from_idx
ORDER BY idx
LIMIT @lim;

-- name: SearchActionsLogRows :many
-- Rows whose content matches pattern (ILIKE, escaped by the caller).
SELECT idx, at, content FROM actions_log_rows
WHERE job_id = @job_id AND idx >= @from_idx AND content ILIKE @pattern
ORDER BY idx
LIMIT @lim;

-- name: DeleteActionsLogRows :exec
DELETE FROM actions_log_rows WHERE job_id = @job_id;

-- name: NotifyActions :exec
SELECT pg_notify(@channel::text, @payload::text);

-- name: BumpActionsTasksVersion :one
UPDATE actions_tasks_version SET version = version + 1 WHERE id RETURNING version;

-- name: GetActionsTasksVersion :one
SELECT version FROM actions_tasks_version WHERE id;

-- ---- secrets and variables ----

-- name: UpsertActionsSecret :one
INSERT INTO actions_secrets (id, scope, owner_id, repo_id, environment, name, sealed, created_by)
VALUES (@id, @scope, @owner_id, @repo_id, @environment, @name, @sealed, @created_by)
ON CONFLICT (scope, scope_id, environment, name) DO UPDATE
SET sealed = EXCLUDED.sealed, updated_at = now()
RETURNING id, scope, owner_id, repo_id, environment, name, created_at, updated_at;

-- name: ListActionsSecretNames :many
SELECT id, scope, owner_id, repo_id, environment, name, created_at, updated_at FROM actions_secrets
WHERE scope = @scope AND scope_id = @scope_id AND environment = @environment
ORDER BY name;

-- name: DeleteActionsSecret :execrows
DELETE FROM actions_secrets
WHERE scope = @scope AND scope_id = @scope_id AND environment = @environment AND name = @name;

-- name: ListActionsSecretsForJob :many
-- Every secret visible to a job; the caller resolves the precedence.
SELECT * FROM actions_secrets
WHERE scope = 'instance'
   OR (scope = 'org' AND owner_id = @owner_id)
   OR (scope = 'repo' AND repo_id = @repo_id)
   OR (scope = 'environment' AND repo_id = @repo_id AND environment = @environment);

-- name: UpsertActionsVariable :one
INSERT INTO actions_variables (id, scope, owner_id, repo_id, environment, name, value, created_by)
VALUES (@id, @scope, @owner_id, @repo_id, @environment, @name, @value, @created_by)
ON CONFLICT (scope, scope_id, environment, name) DO UPDATE
SET value = EXCLUDED.value, updated_at = now()
RETURNING *;

-- name: ListActionsVariables :many
SELECT * FROM actions_variables
WHERE scope = @scope AND scope_id = @scope_id AND environment = @environment
ORDER BY name;

-- name: DeleteActionsVariable :execrows
DELETE FROM actions_variables
WHERE scope = @scope AND scope_id = @scope_id AND environment = @environment AND name = @name;

-- name: ListActionsVariablesForJob :many
SELECT * FROM actions_variables
WHERE scope = 'instance'
   OR (scope = 'org' AND owner_id = @owner_id)
   OR (scope = 'repo' AND repo_id = @repo_id)
   OR (scope = 'environment' AND repo_id = @repo_id AND environment = @environment);

-- ---- environments ----

-- name: UpsertActionsEnvironment :one
INSERT INTO actions_environments (id, repo_id, name, require_approval, reviewers)
VALUES (@id, @repo_id, @name, @require_approval, @reviewers)
ON CONFLICT (repo_id, name) DO UPDATE
SET require_approval = EXCLUDED.require_approval, reviewers = EXCLUDED.reviewers, updated_at = now()
RETURNING *;

-- name: GetActionsEnvironment :one
SELECT * FROM actions_environments WHERE repo_id = @repo_id AND name = @name;

-- name: ListActionsEnvironments :many
SELECT * FROM actions_environments WHERE repo_id = @repo_id ORDER BY name;

-- name: DeleteActionsEnvironment :execrows
DELETE FROM actions_environments WHERE repo_id = @repo_id AND name = @name;

-- ---- schedules ----

-- name: DeleteActionsSchedules :exec
DELETE FROM actions_schedules WHERE repo_id = @repo_id;

-- name: InsertActionsSchedule :exec
INSERT INTO actions_schedules (id, repo_id, workflow_path, cron, next_at)
VALUES (@id, @repo_id, @workflow_path, @cron, @next_at)
ON CONFLICT (repo_id, workflow_path, cron) DO NOTHING;

-- name: ClaimDueActionsSchedules :many
SELECT * FROM actions_schedules WHERE next_at <= now() ORDER BY next_at LIMIT 100 FOR UPDATE SKIP LOCKED;

-- name: SetActionsScheduleNext :exec
UPDATE actions_schedules SET next_at = @next_at WHERE id = @id;

-- name: LockActionsGroup :exec
-- Serializes the concurrency decisions of one group (or one repository's
-- schedules) for the rest of the transaction.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: ListenActionsTasks :exec
-- Runners long-polling FetchTask wait on this channel.
LISTEN ervisio_actions_tasks;

-- name: ListenActionsLogs :exec
-- Log followers wait on this channel ("<job id>:<length>").
LISTEN ervisio_actions_logs;

-- GitHub Actions import (ghimport.go): external runs and imported state.

-- name: ListActionsRunKeys :many
-- One page of the runs of a repository, newest first, merged with the
-- external runs read from GitHub when with_external is set.
SELECT id, external, created_at FROM (
    SELECT r.id, false::boolean AS external, r.created_at FROM actions_runs r
    WHERE r.repo_id = @repo_id
      AND (@workflow_path::text = '' OR r.workflow_path = @workflow_path::text)
      AND (@event::text = '' OR r.event = @event::text)
      AND (@status::text = '' OR r.status = @status::text OR r.conclusion = @status::text)
      AND (@ref::text = '' OR r.ref = @ref::text)
      AND (@sha::text = '' OR r.sha = @sha::text)
      AND (@query::text = '' OR strpos(lower(r.title), lower(@query::text)) > 0
           OR strpos(lower(r.workflow_name), lower(@query::text)) > 0
           OR strpos(lower(regexp_replace(r.ref, '^refs/[a-z]+/', '')), lower(@query::text)) > 0
           OR starts_with(r.sha, lower(@query::text)) OR '#' || r.run_number = @query::text)
      AND (@actor::text = '' OR lower(r.system_actor) = lower(@actor::text)
           OR r.actor_id = (SELECT n.id FROM namespaces n WHERE n.name_lower = lower(@actor::text)))
      AND (sqlc.narg('created_from')::timestamptz IS NULL OR r.created_at >= sqlc.narg('created_from')::timestamptz)
      AND (sqlc.narg('created_to')::timestamptz IS NULL OR r.created_at < sqlc.narg('created_to')::timestamptz)
    UNION ALL
    SELECT x.id, true::boolean AS external, x.created_at FROM actions_external_runs x
    WHERE @with_external::boolean AND x.repo_id = @repo_id
      AND (@workflow_path::text = '' OR x.workflow_path = @workflow_path::text)
      AND (@event::text = '' OR x.event = @event::text)
      AND (@status::text = '' OR x.status = @status::text OR x.conclusion = @status::text)
      AND (@ref::text = '' OR x.ref = @ref::text)
      AND (@sha::text = '' OR x.sha = @sha::text)
      AND (@query::text = '' OR strpos(lower(x.title), lower(@query::text)) > 0
           OR strpos(lower(x.workflow_name), lower(@query::text)) > 0
           OR strpos(lower(regexp_replace(x.ref, '^refs/[a-z]+/', '')), lower(@query::text)) > 0
           OR starts_with(x.sha, lower(@query::text)) OR '#' || x.run_number = @query::text)
      AND (@actor::text = '' OR lower(x.actor_login) = lower(@actor::text))
      AND (sqlc.narg('created_from')::timestamptz IS NULL OR x.created_at >= sqlc.narg('created_from')::timestamptz)
      AND (sqlc.narg('created_to')::timestamptz IS NULL OR x.created_at < sqlc.narg('created_to')::timestamptz)
) k
ORDER BY created_at DESC, id DESC
LIMIT @lim OFFSET @off;

-- name: ListActionsRunsByIDs :many
SELECT * FROM actions_runs WHERE id = ANY(@ids::uuid[]);

-- name: ListActionsExternalRunsByIDs :many
SELECT * FROM actions_external_runs WHERE id = ANY(@ids::uuid[]);

-- name: CountActionsExternalRuns :one
SELECT count(*) FROM actions_external_runs
WHERE repo_id = @repo_id
  AND (@workflow_path::text = '' OR workflow_path = @workflow_path::text)
  AND (@event::text = '' OR event = @event::text)
  AND (@status::text = '' OR status = @status::text OR conclusion = @status::text)
  AND (@ref::text = '' OR ref = @ref::text)
  AND (@sha::text = '' OR sha = @sha::text)
  AND (@query::text = '' OR strpos(lower(title), lower(@query::text)) > 0
       OR strpos(lower(workflow_name), lower(@query::text)) > 0
       OR strpos(lower(regexp_replace(ref, '^refs/[a-z]+/', '')), lower(@query::text)) > 0
       OR starts_with(sha, lower(@query::text)) OR '#' || run_number = @query::text)
  AND (@actor::text = '' OR lower(actor_login) = lower(@actor::text))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR created_at >= sqlc.narg('created_from')::timestamptz)
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR created_at < sqlc.narg('created_to')::timestamptz);

-- name: ListActionsExternalWorkflows :many
-- The workflow files of the runs read from GitHub, with their last name.
SELECT DISTINCT ON (workflow_path) workflow_path, workflow_name, created_at
FROM actions_external_runs WHERE repo_id = @repo_id AND workflow_path <> ''
ORDER BY workflow_path, created_at DESC;

-- name: UpsertActionsExternalRun :exec
INSERT INTO actions_external_runs (id, repo_id, provider, external_id, run_number, attempt, workflow_path,
    workflow_name, event, ref, sha, title, status, conclusion, actor_login, html_url, started_at, created_at, updated_at)
VALUES (@id, @repo_id, 'github', @external_id, @run_number, @attempt, @workflow_path, @workflow_name, @event, @ref,
    @sha, @title, @status, @conclusion, @actor_login, @html_url, @started_at, @created_at, @updated_at)
ON CONFLICT (repo_id, provider, external_id) DO UPDATE
SET run_number = EXCLUDED.run_number, attempt = EXCLUDED.attempt, workflow_path = EXCLUDED.workflow_path,
    workflow_name = EXCLUDED.workflow_name, event = EXCLUDED.event, ref = EXCLUDED.ref, sha = EXCLUDED.sha,
    title = EXCLUDED.title, status = EXCLUDED.status, conclusion = EXCLUDED.conclusion,
    actor_login = EXCLUDED.actor_login, html_url = EXCLUDED.html_url, started_at = EXCLUDED.started_at,
    updated_at = EXCLUDED.updated_at;

-- name: PruneActionsExternalRuns :exec
-- Keeps the newest external runs of a repository (keep of them).
DELETE FROM actions_external_runs d
WHERE d.repo_id = @repo_id AND d.id NOT IN (
    SELECT k.id FROM actions_external_runs k WHERE k.repo_id = @repo_id
    ORDER BY k.created_at DESC, k.id DESC LIMIT @keep);

-- name: GetActionsGitHubImport :one
SELECT * FROM actions_github_imports WHERE repo_id = @repo_id;

-- name: SaveActionsGitHubImport :exec
INSERT INTO actions_github_imports (repo_id, secret_names, variables_imported, variables_skipped, runs_imported,
    last_error, imported_at, runs_synced_at)
VALUES (@repo_id, @secret_names, @variables_imported, @variables_skipped, @runs_imported, @last_error, now(),
    CASE WHEN @runs_synced::boolean THEN now() END)
ON CONFLICT (repo_id) DO UPDATE
SET secret_names = EXCLUDED.secret_names, variables_imported = EXCLUDED.variables_imported,
    variables_skipped = EXCLUDED.variables_skipped, runs_imported = EXCLUDED.runs_imported,
    last_error = EXCLUDED.last_error, imported_at = now(),
    runs_synced_at = COALESCE(EXCLUDED.runs_synced_at, actions_github_imports.runs_synced_at), updated_at = now();

-- name: SetActionsGitHubRunsSynced :exec
UPDATE actions_github_imports SET runs_synced_at = now(), updated_at = now() WHERE repo_id = @repo_id;

-- name: ListActionsRepoSecretKeys :many
-- The secrets of a repository and of its environments.
SELECT environment, name FROM actions_secrets
WHERE repo_id = @repo_id AND scope IN ('repo', 'environment');

-- name: ListActionsRepoVariableKeys :many
SELECT environment, name FROM actions_variables
WHERE repo_id = @repo_id AND scope IN ('repo', 'environment');

-- name: AdminActionsJobBuckets :many
-- Completed jobs since @since per bucket of @step_seconds (bucket 0 starts at
-- @since), for the admin overview chart. Failed and timed out jobs count as
-- failures; cancelled and skipped jobs are left out.
SELECT floor(extract(epoch FROM j.completed_at - sqlc.arg(since)::timestamptz) / sqlc.arg(step_seconds)::int)::int AS bucket,
       count(*) FILTER (WHERE j.conclusion = 'success')::bigint AS success,
       count(*) FILTER (WHERE j.conclusion IN ('failure', 'timed_out'))::bigint AS failure
FROM actions_jobs j
WHERE j.status = 'completed' AND j.completed_at >= sqlc.arg(since)::timestamptz
  AND j.origin_job_id IS NULL AND NOT j.superseded
GROUP BY 1
ORDER BY 1;

-- name: CountQueuedActionsJobs :one
SELECT count(*)::bigint FROM actions_jobs WHERE status = 'queued';

-- ---- AWS CodeBuild reserve ----

-- name: GetActionsCodeBuild :one
SELECT * FROM actions_codebuild WHERE id = 1;

-- name: UpsertActionsCodeBuild :one
-- Saving the settings clears the error and the pause after an error.
INSERT INTO actions_codebuild (id, enabled, region, project, access_key_id, secret_key, default_size, sizes, overflow,
    overflow_after, overflow_labels, max_builds, host_mode, image, runner_version, updated_by, updated_at)
VALUES (1, @enabled, @region, @project, @access_key_id, @secret_key, @default_size, @sizes, @overflow,
    @overflow_after, @overflow_labels, @max_builds, @host_mode, @image, @runner_version, @updated_by, now())
ON CONFLICT (id) DO UPDATE
SET enabled = EXCLUDED.enabled, region = EXCLUDED.region, project = EXCLUDED.project,
    access_key_id = EXCLUDED.access_key_id, secret_key = EXCLUDED.secret_key, default_size = EXCLUDED.default_size,
    sizes = EXCLUDED.sizes, overflow = EXCLUDED.overflow, overflow_after = EXCLUDED.overflow_after,
    overflow_labels = EXCLUDED.overflow_labels, max_builds = EXCLUDED.max_builds, host_mode = EXCLUDED.host_mode,
    image = EXCLUDED.image, runner_version = EXCLUDED.runner_version, paused_until = NULL, last_error = '',
    last_error_at = NULL, updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- name: DeleteActionsCodeBuild :execrows
DELETE FROM actions_codebuild WHERE id = 1;

-- name: SetActionsCodeBuildError :exec
-- A failed AWS call: no new build starts for pause seconds.
UPDATE actions_codebuild
SET last_error = @error, last_error_at = now(), paused_until = now() + make_interval(secs => @pause::int)
WHERE id = 1;

-- name: ClearActionsCodeBuildError :exec
UPDATE actions_codebuild SET last_error = '', last_error_at = NULL, paused_until = NULL
WHERE id = 1 AND (last_error <> '' OR paused_until IS NOT NULL);

-- name: CountLiveActionsCodeBuildBuilds :one
SELECT count(*) FROM actions_codebuild_builds WHERE status IN ('starting', 'running');

-- name: ListActionsCodeBuildCandidates :many
-- Queued jobs a CodeBuild runner should take: every runs-on label among
-- the CodeBuild ones, and either a codebuild label asked for or, with
-- overflow on, a wait since queued_before. Jobs with a live build, with
-- max_attempts failed starts or held by the matrix max-parallel are left.
SELECT j.id, j.runs_on, j.timeout_minutes FROM actions_jobs j
WHERE j.status = 'queued'
  AND cardinality(j.runs_on) > 0
  AND j.runs_on <@ (@overflow_labels::text[] || @explicit_labels::text[])
  AND (j.runs_on && @explicit_labels::text[] OR (@overflow::boolean AND j.updated_at < @queued_before))
  AND NOT EXISTS (SELECT 1 FROM actions_codebuild_builds b
                  WHERE b.job_id = j.id AND b.status IN ('starting', 'running'))
  AND (SELECT count(*) FROM actions_codebuild_builds b
       WHERE b.job_id = j.id AND b.status = 'failed' AND NOT b.claimed) < @max_attempts::int
  AND (j.max_parallel = 0 OR (
      SELECT count(*) FROM actions_jobs s
      WHERE s.run_id = j.run_id AND s.attempt = j.attempt AND s.job_key = j.job_key AND s.status = 'in_progress'
  ) < j.max_parallel)
ORDER BY j.created_at, j.id
LIMIT @lim;

-- name: InsertActionsCodeBuildBuild :one
-- Returns no row when the job already has a live build.
INSERT INTO actions_codebuild_builds (id, job_id, size, reason)
VALUES (@id, @job_id, @size, @reason)
ON CONFLICT (job_id) WHERE status IN ('starting', 'running') DO NOTHING
RETURNING *;

-- name: StartedActionsCodeBuildBuild :exec
UPDATE actions_codebuild_builds SET build_id = @build_id, status = 'running', updated_at = now()
WHERE id = @id AND status = 'starting';

-- name: FinishActionsCodeBuildBuild :exec
UPDATE actions_codebuild_builds SET status = @status, error = @error, finished_at = now(), updated_at = now()
WHERE id = @id AND status IN ('starting', 'running');

-- name: ClaimedActionsCodeBuildBuild :exec
-- The runner of the build took its job.
UPDATE actions_codebuild_builds SET claimed = true, runner_id = @runner_id, updated_at = now()
WHERE job_id = @job_id AND status IN ('starting', 'running');

-- name: ListLiveActionsCodeBuildBuilds :many
SELECT b.id, b.job_id, b.build_id, b.status, b.claimed, b.created_at, j.status AS job_status
FROM actions_codebuild_builds b
JOIN actions_jobs j ON j.id = b.job_id
WHERE b.status IN ('starting', 'running')
ORDER BY b.created_at;

-- name: ListActionsCodeBuildBuilds :many
SELECT sqlc.embed(b), j.name AS job_name, j.run_id, j.status AS job_status, j.conclusion AS job_conclusion,
    run.run_number, n.name AS owner_name, r.name AS repo_name
FROM actions_codebuild_builds b
JOIN actions_jobs j ON j.id = b.job_id
JOIN actions_runs run ON run.id = j.run_id
JOIN repos r ON r.id = j.repo_id
JOIN namespaces n ON n.id = r.owner_id
ORDER BY b.created_at DESC
LIMIT @lim;

-- Build cache on the runner machines.

-- name: GetActionsBuildCacheSettings :one
SELECT * FROM actions_build_cache_settings WHERE repo_id = @repo_id;

-- name: PutActionsBuildCacheSettings :one
INSERT INTO actions_build_cache_settings (repo_id, enabled, keep_days, folders, updated_by)
VALUES (@repo_id, @enabled, @keep_days, @folders, @updated_by)
ON CONFLICT (repo_id) DO UPDATE
SET enabled = excluded.enabled, keep_days = excluded.keep_days, folders = excluded.folders, updated_by = excluded.updated_by,
    updated_at = now()
RETURNING *;

-- name: ClearActionsBuildCaches :exec
-- Everything the runners saved for the repository until now is to go.
INSERT INTO actions_build_cache_settings (repo_id, epoch, updated_by) VALUES (@repo_id, 1, @updated_by)
ON CONFLICT (repo_id) DO UPDATE SET epoch = actions_build_cache_settings.epoch + 1;

-- name: MarkActionsBuildCachesDeleted :many
-- Marks the entries of a repository as deleted, one of them when entry is
-- given; the runners delete them at their next heartbeat.
UPDATE actions_build_caches SET deleted_at = now()
WHERE repo_id = @repo_id AND deleted_at IS NULL
  AND (sqlc.narg('runner_id')::uuid IS NULL OR runner_id = sqlc.narg('runner_id')::uuid)
  AND (sqlc.narg('entry')::text IS NULL OR entry = sqlc.narg('entry')::text)
RETURNING bytes;

-- name: ListActionsBuildCaches :many
SELECT c.*, r.name AS runner_name, r.online AS runner_online, r.last_seen_at AS runner_seen_at
FROM actions_build_caches c JOIN actions_runners r ON r.id = c.runner_id
WHERE c.repo_id = @repo_id
ORDER BY c.used_at DESC, c.runner_id, c.entry
LIMIT 500;

-- name: SetActionsRunnerBuildCache :exec
UPDATE actions_runners SET build_cache = @build_cache WHERE id = @id;

-- name: UpsertActionsBuildCache :exec
-- An entry of a report. The deletion of an older version is done; a
-- repository outside the scope of the runner is ignored.
INSERT INTO actions_build_caches (runner_id, entry, repo_id, kind, scope, job_key, bytes, parts, run_id, run_number, workflow, saved_at, used_at)
SELECT rn.id, @entry, r.id, @kind, @scope, @job_key, @bytes, @parts, @run_id, @run_number, @workflow, @saved_at, @used_at
FROM actions_runners rn JOIN repos r ON r.id = @repo_id
WHERE rn.id = @runner_id
  AND (rn.scope = 'instance' OR (rn.scope = 'org' AND rn.owner_id = r.owner_id) OR (rn.scope = 'repo' AND rn.repo_id = r.id))
ON CONFLICT (runner_id, repo_id, entry) DO UPDATE
SET kind = excluded.kind, scope = excluded.scope, job_key = excluded.job_key, bytes = excluded.bytes, parts = excluded.parts,
    run_id = excluded.run_id, run_number = excluded.run_number, workflow = excluded.workflow, used_at = excluded.used_at, saved_at = excluded.saved_at,
    deleted_at = CASE WHEN excluded.saved_at > actions_build_caches.saved_at THEN NULL ELSE actions_build_caches.deleted_at END;

-- name: DeleteMissingActionsBuildCaches :exec
-- The entries a runner does not report any more, as "<repository>/<entry>".
DELETE FROM actions_build_caches
WHERE runner_id = @runner_id AND NOT (repo_id::text || '/' || entry = ANY(@present::text[]));

-- name: ListActionsBuildCacheRules :many
-- The rules of the repositories a runner keeps something of. One that is gone,
-- or that the runner does not work for (any more), is not found.
SELECT q.id::uuid AS repo_id, (r.id IS NOT NULL)::boolean AS found, COALESCE(s.enabled, true)::boolean AS enabled,
       COALESCE(s.keep_days, 7)::integer AS keep_days, COALESCE(s.epoch, 0)::bigint AS epoch
FROM unnest(@repo_ids::uuid[]) AS q(id)
JOIN actions_runners rn ON rn.id = @runner_id
LEFT JOIN repos r ON r.id = q.id
  AND (rn.scope = 'instance' OR (rn.scope = 'org' AND rn.owner_id = r.owner_id) OR (rn.scope = 'repo' AND rn.repo_id = r.id))
LEFT JOIN actions_build_cache_settings s ON s.repo_id = r.id
ORDER BY q.id;

-- name: ListDeletedActionsBuildCaches :many
SELECT repo_id, entry, saved_at FROM actions_build_caches
WHERE runner_id = @runner_id AND deleted_at IS NOT NULL
ORDER BY repo_id, entry;
