-- +goose Up
ALTER TABLE account_confirmations
    ADD COLUMN failed_attempts smallint NOT NULL DEFAULT 0
    CONSTRAINT account_confirmations_failed_attempts_valid CHECK (failed_attempts BETWEEN 0 AND 2);

-- Existing confirmation tokens use the old opaque-token format.
DELETE FROM account_confirmations;

-- +goose Down
ALTER TABLE account_confirmations DROP COLUMN failed_attempts;
