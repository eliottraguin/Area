-- +goose Up
ALTER TABLE account_confirmations
    ALTER COLUMN token_hash DROP NOT NULL,
    ADD COLUMN deliver_after timestamptz;
CREATE INDEX account_confirmations_pending ON account_confirmations (deliver_after)
    WHERE deliver_after IS NOT NULL;

-- +goose Down
DELETE FROM account_confirmations WHERE token_hash IS NULL;
DROP INDEX account_confirmations_pending;
ALTER TABLE account_confirmations DROP COLUMN deliver_after, ALTER COLUMN token_hash SET NOT NULL;
