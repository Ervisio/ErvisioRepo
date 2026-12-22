-- +goose Up
-- Refresh token families of the MCP connectors. Each sign-in of a client
-- starts a family; a refresh token presented again after the grace window
-- revokes the tokens of its family and leaves the grant, with the
-- permissions the user chose, in place. The tokens issued before form one
-- family per grant.

ALTER TABLE oauth_refresh_tokens ADD COLUMN family_id uuid;
UPDATE oauth_refresh_tokens SET family_id = grant_id;
ALTER TABLE oauth_refresh_tokens ALTER COLUMN family_id SET NOT NULL;
CREATE INDEX oauth_refresh_tokens_family ON oauth_refresh_tokens (family_id);

ALTER TABLE tokens ADD COLUMN connector_family_id uuid;
UPDATE tokens SET connector_family_id = connector_grant_id WHERE connector_grant_id IS NOT NULL;

-- Activity and usage of a connection (Settings > AI connections).
CREATE INDEX audit_log_connector ON audit_log (target_id, id) WHERE target_type = 'connector_grant';
