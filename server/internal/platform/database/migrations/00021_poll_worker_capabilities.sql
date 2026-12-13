-- +goose Up
-- Each running worker advertises its own supported polling queues. Stale
-- rows are ignored so a crash cannot leave a capability permanently active.
CREATE TABLE poll_worker_capabilities (
    worker_id uuid PRIMARY KEY,
    queues text[] NOT NULL,
    beat_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
DROP TABLE poll_worker_capabilities;
