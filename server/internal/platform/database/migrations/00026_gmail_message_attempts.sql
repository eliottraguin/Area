-- +goose Up
-- A reservation survives crashes where Gmail may have accepted a message.
CREATE TABLE gmail_message_attempts (
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    node_key text NOT NULL,
    PRIMARY KEY (run_id, node_key)
);

CREATE TABLE gmail_rate_limit_windows (
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    node_key text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (run_id, node_key)
);

-- +goose Down
DROP TABLE gmail_rate_limit_windows;
DROP TABLE gmail_message_attempts;
