-- +goose Up
-- GitHub does not accept an idempotency key for issue creation. Reserve
-- before sending so a lost response cannot cause another POST on redelivery.
CREATE TABLE github_issue_attempts (
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    node_key text NOT NULL,
    PRIMARY KEY (run_id, node_key)
);

-- +goose Down
DROP TABLE github_issue_attempts;
