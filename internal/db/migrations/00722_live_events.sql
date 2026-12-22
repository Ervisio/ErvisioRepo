-- +goose Up
-- Live changes for the event streams (GET /user/events): the channel
-- erepo_live says what changed, never the content. Triggers see every
-- write, whatever part of the server makes it; identical payloads of one
-- transaction are delivered once.

-- +goose StatementBegin
CREATE FUNCTION live_run_changed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('erepo_live', json_build_object('k', 'run', 'r', NEW.repo_id, 'i', NEW.id,
                                                      't', NEW.status, 'c', NEW.conclusion)::text);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER actions_runs_live_insert AFTER INSERT ON actions_runs
    FOR EACH ROW EXECUTE FUNCTION live_run_changed();
CREATE TRIGGER actions_runs_live_update AFTER UPDATE OF status, conclusion ON actions_runs
    FOR EACH ROW WHEN (OLD.status <> NEW.status OR OLD.conclusion <> NEW.conclusion)
    EXECUTE FUNCTION live_run_changed();

-- +goose StatementBegin
CREATE FUNCTION live_todo_changed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('erepo_live', json_strip_nulls(json_build_object('k', 'todo', 'r', NEW.repo_id,
                                                                       'g', NEW.org_id))::text);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER shared_todos_live AFTER INSERT OR UPDATE ON shared_todos
    FOR EACH ROW EXECUTE FUNCTION live_todo_changed();

-- +goose StatementBegin
CREATE FUNCTION live_inbox_changed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('erepo_live', json_build_object('k', 'inbox', 'u', NEW.user_id)::text);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER notification_threads_live_insert AFTER INSERT ON notification_threads
    FOR EACH ROW EXECUTE FUNCTION live_inbox_changed();
CREATE TRIGGER notification_threads_live_update AFTER UPDATE OF unread, done, updated_at ON notification_threads
    FOR EACH ROW WHEN (OLD.unread <> NEW.unread OR OLD.done <> NEW.done OR OLD.updated_at <> NEW.updated_at)
    EXECUTE FUNCTION live_inbox_changed();
