-- +goose Up
-- Module identity: accounts, external (OIDC) identities, server-side sessions.

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    email         text        NOT NULL,
    password_hash text,
    role          text        NOT NULL DEFAULT 'user',
    disabled_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_role_valid CHECK (role IN ('user', 'admin')),
    CONSTRAINT users_email_not_blank CHECK (btrim(email) <> '')
);

-- One account per address, whatever the case of the input.
CREATE UNIQUE INDEX users_email_lower ON users (lower(email));

CREATE TABLE external_identities (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider   text        NOT NULL,
    subject    text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- A provider account signs in to one AREA user only.
    CONSTRAINT external_identities_provider_subject UNIQUE (provider, subject)
);
CREATE INDEX external_identities_user_id ON external_identities (user_id);

-- Opaque, revocable sessions. Only the hash of the token is stored.
CREATE TABLE sessions (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz
);
CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- +goose Down
DROP TABLE sessions;
DROP TABLE external_identities;
DROP TABLE users;
