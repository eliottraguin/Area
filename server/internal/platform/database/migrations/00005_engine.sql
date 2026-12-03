-- +goose Up
-- Module engine: runs and execution checkpoints.
--
-- A run is created in the same transaction as its hook event and its River
-- job (InsertTx), so a crash between detecting an event and starting work
-- leaves either all three or none.

CREATE TABLE runs (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    workflow_id uuid        NOT NULL,
    event_id    uuid        NOT NULL,
    status      text        NOT NULL DEFAULT 'queued',
    error       text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    started_at  timestamptz,
    finished_at timestamptz,
    CONSTRAINT runs_workflow FOREIGN KEY (workflow_id)
        REFERENCES workflows (id) ON DELETE CASCADE,
    -- The event must belong to the run's workflow.
    CONSTRAINT runs_event FOREIGN KEY (workflow_id, event_id)
        REFERENCES hook_events (workflow_id, id) ON DELETE CASCADE,
    CONSTRAINT runs_status_valid CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
    -- One run per event: a duplicate delivery cannot start the work twice.
    CONSTRAINT runs_event_id UNIQUE (event_id)
);
CREATE INDEX runs_workflow_created ON runs (workflow_id, created_at DESC);
CREATE INDEX runs_active ON runs (status) WHERE status IN ('queued', 'running');

-- One row per completed node of a run. The primary key is also the
-- idempotency key of its side effect (run_id:node_key): a redelivered job
-- skips nodes that already have a checkpoint. node_key is not a foreign key
-- on purpose, so history survives an edit of the workflow.
CREATE TABLE run_checkpoints (
    run_id       uuid        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    node_key     text        NOT NULL,
    status       text        NOT NULL,
    output       jsonb       NOT NULL DEFAULT '{}',
    error        text,
    attempts     integer     NOT NULL DEFAULT 1,
    completed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, node_key),
    CONSTRAINT run_checkpoints_status_valid CHECK (status IN ('succeeded', 'failed', 'skipped')),
    CONSTRAINT run_checkpoints_output_object CHECK (jsonb_typeof(output) = 'object'),
    CONSTRAINT run_checkpoints_attempts_positive CHECK (attempts >= 1)
);

-- +goose Down
DROP TABLE run_checkpoints;
DROP TABLE runs;
