-- +goose Up
-- Build cache on the runner machines: the caches of the tools and the build
-- folders a runner keeps between the jobs of a repository.

-- What a repository chose; no row means the defaults.
--   keep_days  days an entry stays after its last use, 0 until it is removed.
--              More than 7, or 0, is decided by the staff of the instance.
--   folders    further folders of the workspace to keep.
--   epoch      grows when somebody clears the caches: runners drop what they
--              saved before, also the ones that are offline now.
CREATE TABLE actions_build_cache_settings (
    repo_id    uuid        PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
    enabled    boolean     NOT NULL DEFAULT true,
    keep_days  integer     NOT NULL DEFAULT 7 CHECK (keep_days BETWEEN 0 AND 3650),
    folders    text[]      NOT NULL DEFAULT '{}',
    epoch      bigint      NOT NULL DEFAULT 0,
    updated_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- What each runner keeps, as it last reported. The files are on the runner.
--   scope       branch:<name>, pull:<number>, tags or protected-tags.
--   deleted_at  somebody deleted the entry; the runner has not done it yet.
CREATE TABLE actions_build_caches (
    runner_id  uuid        NOT NULL REFERENCES actions_runners (id) ON DELETE CASCADE,
    entry      text        NOT NULL CHECK (length(entry) BETWEEN 1 AND 64),
    repo_id    uuid        NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('tools', 'folders')),
    scope      text        NOT NULL CHECK (length(scope) <= 1100),
    job_key    text        NOT NULL DEFAULT '' CHECK (length(job_key) <= 1024),
    bytes      bigint      NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    parts      jsonb       NOT NULL DEFAULT '[]',
    run_id     uuid,
    run_number bigint      NOT NULL DEFAULT 0,
    workflow   text        NOT NULL DEFAULT '',
    saved_at   timestamptz NOT NULL,
    used_at    timestamptz NOT NULL,
    deleted_at timestamptz,
    PRIMARY KEY (runner_id, repo_id, entry)
);

CREATE INDEX actions_build_caches_repo ON actions_build_caches (repo_id);

-- actions_runners.build_cache: the last report without its entries, NULL for
-- runners that do not know the build cache.
-- actions_jobs.build_cache: how the job used it, NULL when unknown.
ALTER TABLE actions_runners ADD COLUMN build_cache jsonb;
ALTER TABLE actions_jobs ADD COLUMN build_cache jsonb;
