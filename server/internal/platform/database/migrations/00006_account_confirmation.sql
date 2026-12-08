-- +goose Up
ALTER TABLE users ADD COLUMN confirmed_at timestamptz;

CREATE TABLE account_confirmations (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE account_confirmations;
ALTER TABLE users DROP COLUMN confirmed_at;
