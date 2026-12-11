-- +goose Up
-- One row, rewritten by every running worker: its age tells /health whether
-- anything still works the queue. Times come from PostgreSQL only, so the
-- clocks of the api and worker containers never matter.
CREATE TABLE worker_heartbeat (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    beat_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE worker_heartbeat;
