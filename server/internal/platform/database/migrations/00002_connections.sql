-- +goose Up
-- Module connections: a user's subscription to a service and its OAuth
-- tokens. Tokens are encrypted by the application (key_id || nonce ||
-- ciphertext) before they reach this table; the database never sees them
-- in clear.

CREATE TABLE connections (
    id               uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    service          text        NOT NULL,
    account_label    text,
    scopes           text[]      NOT NULL DEFAULT '{}',
    token_ciphertext bytea,
    token_expires_at timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT connections_service_not_blank CHECK (btrim(service) <> ''),
    -- One subscription per service and user.
    CONSTRAINT connections_user_service UNIQUE (user_id, service)
);

-- +goose Down
DROP TABLE connections;
