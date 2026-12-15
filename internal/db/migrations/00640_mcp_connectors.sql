-- +goose Up
-- MCP connectors (docs/MCP-PLAN.md M1-M2). AI clients (Claude, ChatGPT)
-- register themselves (RFC 7591) as oauth_apps of kind 'connector', with no
-- owner; clients never used are removed after 30 days. A connector grant
-- holds what a user allowed a client: permissions per area, the repositories
-- or owners covered and the destructive flag. Its access tokens (tokens with
-- connector_grant_id, audience <base>/mcp) last one hour; its refresh tokens
-- rotate on every use, and a consumed one presented again revokes the grant.

ALTER TABLE oauth_apps
    ADD COLUMN kind         text NOT NULL DEFAULT 'app' CHECK (kind IN ('app', 'connector')),
    ADD COLUMN last_used_at timestamptz;
ALTER TABLE oauth_apps DROP CONSTRAINT oauth_apps_check;
ALTER TABLE oauth_apps ADD CONSTRAINT oauth_apps_owner_check
    CHECK (is_system OR kind = 'connector' OR owner_id IS NOT NULL);
CREATE INDEX oauth_apps_connectors ON oauth_apps (created_at) WHERE kind = 'connector';

CREATE TABLE connector_grants (
    id             uuid        PRIMARY KEY,
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    app_id         uuid        NOT NULL REFERENCES oauth_apps (id) ON DELETE CASCADE,
    -- App permission names (contents, issues...) and account areas
    -- (profile, notifications, todos, orgs, admin) with level read or write.
    permissions    jsonb       NOT NULL DEFAULT '{}',
    repo_selection text        NOT NULL DEFAULT 'selected' CHECK (repo_selection IN ('all', 'selected')),
    repo_ids       uuid[]      NOT NULL DEFAULT '{}',
    -- Whole owners (users or organizations), future repositories included.
    owner_ids      uuid[]      NOT NULL DEFAULT '{}',
    destructive    boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    last_used_at   timestamptz,
    UNIQUE (app_id, user_id)
);

CREATE INDEX connector_grants_user ON connector_grants (user_id);

CREATE TABLE oauth_refresh_tokens (
    token_hash bytea       PRIMARY KEY CHECK (length(token_hash) = 32),
    grant_id   uuid        NOT NULL REFERENCES connector_grants (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    -- Set when the token was exchanged; kept until expiry to detect reuse.
    used_at    timestamptz
);

CREATE INDEX oauth_refresh_tokens_grant ON oauth_refresh_tokens (grant_id);
CREATE INDEX oauth_refresh_tokens_expires ON oauth_refresh_tokens (expires_at);

ALTER TABLE oauth_codes
    ADD COLUMN resource           text NOT NULL DEFAULT '',
    ADD COLUMN connector_grant_id uuid REFERENCES connector_grants (id) ON DELETE CASCADE;

ALTER TABLE tokens ADD COLUMN connector_grant_id uuid REFERENCES connector_grants (id) ON DELETE CASCADE;
CREATE INDEX tokens_connector_grant ON tokens (connector_grant_id) WHERE connector_grant_id IS NOT NULL;

-- +goose Down
DROP INDEX tokens_connector_grant;
ALTER TABLE tokens DROP COLUMN connector_grant_id;
ALTER TABLE oauth_codes DROP COLUMN connector_grant_id, DROP COLUMN resource;
DROP TABLE oauth_refresh_tokens;
DROP TABLE connector_grants;
DELETE FROM oauth_apps WHERE kind = 'connector';
DROP INDEX oauth_apps_connectors;
ALTER TABLE oauth_apps DROP CONSTRAINT oauth_apps_owner_check;
ALTER TABLE oauth_apps ADD CONSTRAINT oauth_apps_check CHECK (is_system OR owner_id IS NOT NULL);
ALTER TABLE oauth_apps DROP COLUMN last_used_at, DROP COLUMN kind;
