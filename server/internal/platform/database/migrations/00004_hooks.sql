-- +goose Up
-- Module hooks: events detected by polling or webhooks.
--
-- The unique constraint makes the database, not the application, decide
-- that an occurrence exists once per workflow, even when several workers or
-- API replicas see it at the same time:
--   INSERT ... ON CONFLICT (workflow_id, external_id) DO NOTHING

CREATE TABLE hook_events (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    workflow_id uuid        NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    external_id text        NOT NULL,
    payload     jsonb       NOT NULL,
    occurred_at timestamptz,
    seen_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT hook_events_external_id_not_blank CHECK (btrim(external_id) <> ''),
    CONSTRAINT hook_events_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT hook_events_workflow_external_id UNIQUE (workflow_id, external_id),
    -- Target of the composite foreign key of runs.
    CONSTRAINT hook_events_workflow_id_id UNIQUE (workflow_id, id)
);

-- +goose Down
DROP TABLE hook_events;
