-- Sign-in sessions (docs/adr/0004): the browser holds a random token, this table its SHA-256, so a
-- leaked table can't be replayed as cookies. id_token is identity's ID token, AES-GCM encrypted, kept
-- only as the hint identity requires to end its own session on logout.

-- +goose Up
CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY CHECK (length(token_hash) = 32),
    subject    text NOT NULL,
    email      text NOT NULL,
    name       text NOT NULL DEFAULT '',
    id_token   bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- +goose Down
DROP TABLE sessions;
