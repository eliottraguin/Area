-- +goose Up
-- conversations.history has its own per-workspace quota, independent of writes.
CREATE TABLE slack_history_quota (
    workspace text PRIMARY KEY,
    next_read_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE slack_history_quota;
