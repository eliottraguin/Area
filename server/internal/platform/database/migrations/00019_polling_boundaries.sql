-- +goose Up
-- A new consent can refer to a different mailbox. Token refreshes must
-- preserve the boundary, as must edits to a workflow's reactions.
ALTER TABLE connections ADD COLUMN granted_at timestamptz NOT NULL DEFAULT clock_timestamp();
ALTER TABLE workflows ADD COLUMN enabled_since timestamptz NOT NULL DEFAULT clock_timestamp();

-- +goose Down
ALTER TABLE workflows DROP COLUMN enabled_since;
ALTER TABLE connections DROP COLUMN granted_at;
