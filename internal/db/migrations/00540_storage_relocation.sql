-- +goose Up
-- Moving the objects of a policy to a promoted primary walks the rows of that
-- policy on its old target in key order and counts what is left; this index
-- serves both without reading the table.
CREATE INDEX storage_objects_policy_target ON storage_objects (policy, target, key) INCLUDE (size);
