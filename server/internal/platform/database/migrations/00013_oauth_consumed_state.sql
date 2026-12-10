-- +goose Up
-- Keep a consumed state until its grant is stored, so disconnect can invalidate
-- callbacks that are already exchanging their authorization code.
ALTER TABLE oauth_states ADD COLUMN consumed_at timestamptz;

-- +goose Down
ALTER TABLE oauth_states DROP COLUMN consumed_at;
