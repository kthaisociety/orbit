-- The access audit log (docs/adr/0009): one row per change to who may use Orbit, written in the same
-- transaction as the change. Emails, not user IDs, so an entry outlives the user it names.
--
-- Append-only for the application: triggers refuse UPDATE, DELETE and TRUNCATE. The table's owner (the
-- role Orbit connects as) could still drop the triggers or the table; that takes DDL, which no
-- application code path issues outside these migrations. It guards against bugs and ordinary misuse of
-- the app, not against someone holding the database credentials.

-- +goose Up
CREATE TABLE access_events (
    id           bigserial PRIMARY KEY,
    at           timestamptz NOT NULL DEFAULT now(),
    actor        text NOT NULL,
    action       text NOT NULL CHECK (action IN ('user_added', 'role_changed', 'user_removed',
                                                 'admin_handed_over', 'admin_appointed', 'admin_appointed_forced')),
    target_email text NOT NULL,
    old_role     text CHECK (old_role IN ('viewer', 'operator', 'admin')),
    new_role     text CHECK (new_role IN ('viewer', 'operator', 'admin'))
);

CREATE INDEX access_events_at ON access_events (at DESC, id DESC);

-- +goose StatementBegin
CREATE FUNCTION access_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'access_events is append-only' USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER access_events_no_update_or_delete BEFORE UPDATE OR DELETE ON access_events
    FOR EACH ROW EXECUTE FUNCTION access_events_append_only();
CREATE TRIGGER access_events_no_truncate BEFORE TRUNCATE ON access_events
    FOR EACH STATEMENT EXECUTE FUNCTION access_events_append_only();

-- +goose Down
-- Destroys the audit log: the rollback runbook (docs/adr/0009) stops at version 5 so this never runs.
DROP TABLE access_events;
DROP FUNCTION access_events_append_only();
