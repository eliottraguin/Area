-- +goose Up
ALTER TABLE connections ADD COLUMN reconnect_required boolean NOT NULL DEFAULT false;
ALTER TABLE connections ADD COLUMN reconnect_reason text
    CHECK (reconnect_reason IS NULL OR reconnect_reason IN ('grant_expired', 'grant_revoked'));
ALTER TABLE connections ADD CONSTRAINT connections_reconnect_reason_requires_status
    CHECK (reconnect_required OR reconnect_reason IS NULL);

-- +goose Down
ALTER TABLE connections DROP CONSTRAINT connections_reconnect_reason_requires_status;
ALTER TABLE connections DROP COLUMN reconnect_reason;
ALTER TABLE connections DROP COLUMN reconnect_required;
