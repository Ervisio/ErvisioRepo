-- +goose Up
-- Sections of a repository left out of the navigation of the web interface.
-- They keep working at their address.
ALTER TABLE repos ADD COLUMN hidden_sections text[] NOT NULL DEFAULT '{}'
    CHECK (hidden_sections <@ ARRAY['actions', 'releases', 'todo', 'pulls', 'issues']);
