-- +goose Up
ALTER TABLE account_confirmations ADD COLUMN delivery_id uuid;

-- +goose Down
-- Restore pending work to the legacy poller, including sends already queued.
-- Return pending jobs to the legacy poller on downgrade.
UPDATE account_confirmations SET deliver_after = now() WHERE delivery_id IS NOT NULL;
ALTER TABLE account_confirmations DROP COLUMN delivery_id;
