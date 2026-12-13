-- +goose Up
CREATE TABLE github_rate_limit_windows (
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    node_key text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (run_id, node_key)
);

-- +goose Down
DROP TABLE github_rate_limit_windows;
