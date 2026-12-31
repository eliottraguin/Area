-- +goose Up
-- Answers of model nodes, so repeated work needs no call. Only a hash of the
-- request is kept, and each user has their own entries.
CREATE TABLE ai_cache (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    answer text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (user_id, request_hash)
);

-- +goose Down
DROP TABLE ai_cache;
