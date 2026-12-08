-- +goose Up
-- Module hooks: where polling resumes for a workflow.
--
-- A workflow has one trigger, hence one cursor. It is written in the same
-- transaction as the events it covers, so it never moves past an occurrence
-- that was not stored. Its content belongs to the connector (a date, a page
-- token, a provider sequence number).

CREATE TABLE hook_cursors (
    workflow_id uuid PRIMARY KEY REFERENCES workflows (id) ON DELETE CASCADE,
    cursor      text        NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT hook_cursors_cursor_not_empty CHECK (cursor <> '')
);

-- +goose Down
DROP TABLE hook_cursors;
