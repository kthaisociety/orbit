-- Sessions remember which sign-in provider and client made them (docs/adr/0006): one made with another
-- provider or client isn't accepted, so switching from Google to identity-service, or to a new client,
-- signs everyone out. Existing sessions get '' and so end now.

-- +goose Up
ALTER TABLE sessions ADD COLUMN provider text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sessions DROP COLUMN provider;
