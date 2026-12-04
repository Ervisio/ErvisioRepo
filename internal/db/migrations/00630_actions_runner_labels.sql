-- +goose Up
-- Labels an administrator sets on a runner, and labels the server derives
-- from its resource report (size-*, gpu, kvm). match_labels is what jobs
-- are matched against.
ALTER TABLE actions_runners
    ADD COLUMN custom_labels text[] NOT NULL DEFAULT '{}',
    ADD COLUMN auto_labels   text[] NOT NULL DEFAULT '{}';
ALTER TABLE actions_runners
    ADD COLUMN match_labels text[] GENERATED ALWAYS AS (labels || custom_labels || auto_labels) STORED;

-- +goose Down
ALTER TABLE actions_runners
    DROP COLUMN match_labels,
    DROP COLUMN auto_labels,
    DROP COLUMN custom_labels;
