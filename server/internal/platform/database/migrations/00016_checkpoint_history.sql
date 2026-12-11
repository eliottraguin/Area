-- +goose Up
-- Module engine: what the run history shows about each node.
--
-- definition is the workflow as it was when the run was created, so an edit
-- changes neither what is left to run nor what the history shows. The index
-- gains id, the second sort key of the list of runs.
--
-- position is the place of the node in the definition when it ran, so history
-- keeps its order after an edit. branch is only set for a condition. A node
-- skipped because the condition chose the other branch has no attempt.
--
-- Every column is optional or has a default: the previous release can still
-- write checkpoints during a rollback.

ALTER TABLE runs ADD COLUMN definition jsonb;

DROP INDEX runs_workflow_created;
CREATE INDEX runs_workflow_created ON runs (workflow_id, created_at DESC, id DESC);

ALTER TABLE run_checkpoints
    ADD COLUMN position   integer NOT NULL DEFAULT 0,
    ADD COLUMN started_at timestamptz,
    ADD COLUMN branch     text,
    ADD COLUMN error_code text,
    ADD CONSTRAINT run_checkpoints_branch_valid CHECK (branch IS NULL OR branch IN ('then', 'else')),
    DROP CONSTRAINT run_checkpoints_attempts_positive,
    ADD CONSTRAINT run_checkpoints_attempts_not_negative CHECK (attempts >= 0);

-- +goose Down
DELETE FROM run_checkpoints WHERE attempts = 0;
ALTER TABLE run_checkpoints
    DROP CONSTRAINT run_checkpoints_attempts_not_negative,
    ADD CONSTRAINT run_checkpoints_attempts_positive CHECK (attempts >= 1),
    DROP COLUMN error_code,
    DROP COLUMN branch,
    DROP COLUMN started_at,
    DROP COLUMN position;

DROP INDEX runs_workflow_created;
CREATE INDEX runs_workflow_created ON runs (workflow_id, created_at DESC);
ALTER TABLE runs DROP COLUMN definition;
