-- +goose Up
-- Profiles of the AI connections: a user may have several connections of the
-- same app, each with a name, its own permissions and an optional expiry.
-- The connections made before keep an empty name.

ALTER TABLE connector_grants DROP CONSTRAINT connector_grants_app_id_user_id_key;
ALTER TABLE connector_grants
    ADD COLUMN name       text        NOT NULL DEFAULT '',
    ADD COLUMN expires_at timestamptz,
    -- Allows temporary credentials for Git over HTTPS (00701).
    ADD COLUMN git_access boolean     NOT NULL DEFAULT false;
CREATE UNIQUE INDEX connector_grants_name ON connector_grants (app_id, user_id, lower(name));

-- "Workflow files" was offered but never checked: from now on it is. Who
-- could write code, or give a repository an upstream to follow, could change
-- workflows, and keeps doing so.
UPDATE connector_grants
SET permissions = permissions || '{"workflows": "write"}'::jsonb
WHERE (permissions ->> 'contents' = 'write' OR permissions ->> 'administration' = 'write') AND NOT permissions ? 'workflows';
