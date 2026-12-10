-- Who may use Orbit and with which role (docs/adr/0009). A row is access: there's no "disabled" state,
-- revoking deletes the row. Emails are stored in lower case so Alva@ and alva@ are one person. name and
-- last_sign_in_at come from sign-in; added_by is the adding admin's email, or 'cli'.
--
-- subject is bound on first sign-in, with subject_issuer (provider and issuer) saying whose subject it is.
-- After that the same issuer must present the same subject for this email: a recreated account reusing
-- the address is refused until an admin removes and re-adds the user. A new issuer (moving to
-- identity-service) binds afresh.

-- +goose Up
CREATE TABLE users (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email           text NOT NULL UNIQUE CHECK (email = lower(email) AND email LIKE '%_@_%' AND length(email) <= 254),
    role            text NOT NULL CHECK (role IN ('viewer', 'operator', 'admin')),
    name            text NOT NULL DEFAULT '',
    subject         text,
    subject_issuer  text,
    added_by        text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_sign_in_at timestamptz,
    CHECK ((subject IS NULL) = (subject_issuer IS NULL))
);

-- +goose Down
DROP TABLE users;
