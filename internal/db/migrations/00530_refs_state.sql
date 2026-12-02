-- +goose Up
-- Refs state of a repository for the clients that poll it instead of
-- running git fetch (refs-state API, /user/events): refs_seq grows by one
-- at every committed ref update, refs_updated_at is the time of the last.
ALTER TABLE repos
    ADD COLUMN refs_seq        bigint      NOT NULL DEFAULT 0 CHECK (refs_seq >= 0),
    ADD COLUMN refs_updated_at timestamptz NOT NULL DEFAULT now();

UPDATE repos SET refs_seq = manifest_seq, refs_updated_at = updated_at;

-- Peeled annotated tags of a ref snapshot written before snapshots recorded
-- them, computed while the repository was hot (at eviction), so that a cold
-- repository can advertise its refs without being hydrated. One row per
-- repository, for the snapshot of seq; peeled maps ref names to the object
-- their annotated tag points to.
CREATE TABLE git_refs_peeled (
    repo_id    uuid        PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
    seq        bigint      NOT NULL CHECK (seq > 0),
    peeled     jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
