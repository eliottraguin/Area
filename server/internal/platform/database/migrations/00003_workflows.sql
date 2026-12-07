-- +goose Up
-- Module workflows: the definition of a workflow as a graph.
--
-- nodes.params is JSONB because every node type has its own parameters
-- (validated by the catalogue when the workflow is saved). It is always a
-- JSON object; templated values use the key paths of the declared outputs.

CREATE TABLE workflows (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    enabled    boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT workflows_name_not_blank CHECK (btrim(name) <> '')
);
CREATE INDEX workflows_user_id ON workflows (user_id);
CREATE INDEX workflows_enabled ON workflows (id) WHERE enabled;

CREATE TABLE nodes (
    id          uuid PRIMARY KEY DEFAULT uuidv7(),
    workflow_id uuid  NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    -- Stable identifier inside the workflow ("n1", "send_mail"): what
    -- templates, checkpoints and idempotency keys refer to.
    key         text  NOT NULL,
    kind        text  NOT NULL,
    service     text,
    type        text  NOT NULL,
    params      jsonb NOT NULL DEFAULT '{}',
    CONSTRAINT nodes_kind_valid CHECK (kind IN ('trigger', 'condition', 'reaction')),
    CONSTRAINT nodes_params_object CHECK (jsonb_typeof(params) = 'object'),
    CONSTRAINT nodes_workflow_key UNIQUE (workflow_id, key),
    -- Target of the composite foreign keys below.
    CONSTRAINT nodes_workflow_id_id UNIQUE (workflow_id, id)
);

-- An edge only links two nodes of the same workflow: both composite foreign
-- keys carry workflow_id. branch is 'true' or 'false' after a condition.
CREATE TABLE edges (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    workflow_id  uuid NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    from_node_id uuid NOT NULL,
    to_node_id   uuid NOT NULL,
    branch       text,
    CONSTRAINT edges_from_node FOREIGN KEY (workflow_id, from_node_id)
        REFERENCES nodes (workflow_id, id) ON DELETE CASCADE,
    CONSTRAINT edges_to_node FOREIGN KEY (workflow_id, to_node_id)
        REFERENCES nodes (workflow_id, id) ON DELETE CASCADE,
    CONSTRAINT edges_branch_valid CHECK (branch IS NULL OR branch IN ('true', 'false')),
    CONSTRAINT edges_no_self_loop CHECK (from_node_id <> to_node_id)
);
CREATE UNIQUE INDEX edges_unique_link
    ON edges (from_node_id, to_node_id, COALESCE(branch, ''));
CREATE INDEX edges_to_node_id ON edges (workflow_id, to_node_id);

-- +goose Down
DROP TABLE edges;
DROP TABLE nodes;
DROP TABLE workflows;
