-- +goose Up
-- Durable retry state for permanent polling failures, scoped to a grant and trigger version.
CREATE TABLE hook_poll_backoff (
    workflow_id uuid PRIMARY KEY REFERENCES workflows(id) ON DELETE CASCADE,
    node_id uuid NOT NULL,
    version_since timestamptz NOT NULL,
    failures integer NOT NULL CHECK (failures BETWEEN 1 AND 7),
    retry_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE hook_poll_backoff;
