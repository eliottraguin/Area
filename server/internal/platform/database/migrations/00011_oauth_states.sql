-- +goose Up
CREATE TABLE oauth_states (
    state_hash bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    session_id uuid NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    service text NOT NULL CHECK (btrim(service) <> ''),
    return_url text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL
);

CREATE INDEX oauth_states_expires_at ON oauth_states (expires_at);

-- +goose Down
DROP TABLE oauth_states;
