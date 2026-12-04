-- +goose Up
-- My ToDo finds the items assigned to or created by a user across every
-- list with a containment match on the items array.
CREATE INDEX shared_todos_items_idx ON shared_todos USING gin (items jsonb_path_ops);
