-- +goose Up
ALTER TABLE connections DROP CONSTRAINT connections_reconnect_reason_check;
ALTER TABLE connections ADD CONSTRAINT connections_reconnect_reason_check
    CHECK (reconnect_reason IS NULL OR reconnect_reason IN ('grant_expired', 'grant_revoked', 'grant_invalid'));

-- +goose Down
UPDATE connections SET reconnect_reason = NULL WHERE reconnect_reason = 'grant_invalid';
ALTER TABLE connections DROP CONSTRAINT connections_reconnect_reason_check;
ALTER TABLE connections ADD CONSTRAINT connections_reconnect_reason_check
    CHECK (reconnect_reason IS NULL OR reconnect_reason IN ('grant_expired', 'grant_revoked'));
