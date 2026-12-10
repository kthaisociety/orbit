-- Every session belongs to a user (docs/adr/0009): deleting the user deletes their sessions, so revoking
-- access signs them out at once. Sessions from before this have no user and so end now: everyone signs
-- in again once.
--
-- Orbit 1.0.0 inserts sessions without user_id, which NOT NULL refuses. Rolling back to it means
-- running this Down first (`./orbit migrate-down-to 5`, see the runbook in docs/adr/0009).

-- +goose Up
DELETE FROM sessions;
ALTER TABLE sessions ADD COLUMN user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE;
CREATE INDEX sessions_user_id ON sessions (user_id);

-- +goose Down
-- Sessions made for users the old allowlists may not name end too; 1.0.0 checks the allowlists anyway.
DELETE FROM sessions;
ALTER TABLE sessions DROP COLUMN user_id;
