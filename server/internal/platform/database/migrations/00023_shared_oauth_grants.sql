-- +goose Up
-- A rotating provider grant belongs to an external identity, not to an AREA
-- account. Connections refer to it so renewal is serialized across owners.
CREATE TABLE shared_oauth_grants (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    service text NOT NULL,
    tenant_id text NOT NULL,
    subject_id text NOT NULL,
    token_ciphertext bytea NOT NULL,
    token_expires_at timestamptz,
    reconnect_required boolean NOT NULL DEFAULT false,
    reconnect_reason text CHECK (reconnect_reason IS NULL OR reconnect_reason IN ('grant_expired', 'grant_revoked', 'grant_invalid')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT shared_oauth_id_service_unique UNIQUE (id, service),
    CONSTRAINT shared_oauth_identity_unique UNIQUE (service, tenant_id, subject_id),
    CONSTRAINT shared_oauth_identity_nonempty CHECK (btrim(service) <> '' AND btrim(tenant_id) <> '' AND btrim(subject_id) <> ''),
    CONSTRAINT shared_oauth_reason_requires_status CHECK (reconnect_required OR reconnect_reason IS NULL)
);

ALTER TABLE connections ADD COLUMN shared_grant_id uuid;
ALTER TABLE connections ADD CONSTRAINT connections_shared_grant_service_fk
    FOREIGN KEY (shared_grant_id, service) REFERENCES shared_oauth_grants(id, service);
ALTER TABLE connections ADD CONSTRAINT connections_one_grant CHECK (shared_grant_id IS NULL OR token_ciphertext IS NULL);
CREATE INDEX connections_shared_grant ON connections(shared_grant_id) WHERE shared_grant_id IS NOT NULL;

-- Account deletion cascades to connections, so cleanup must not depend only
-- on the explicit disconnect endpoint.
-- +goose StatementBegin
CREATE FUNCTION cleanup_unused_shared_oauth_grant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.shared_grant_id IS NOT NULL AND
       (TG_OP = 'DELETE' OR OLD.shared_grant_id IS DISTINCT FROM NEW.shared_grant_id) THEN
        DELETE FROM shared_oauth_grants g WHERE g.id = OLD.shared_grant_id
            AND NOT EXISTS (SELECT 1 FROM connections c WHERE c.shared_grant_id = g.id);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER connections_cleanup_shared_grant
    AFTER DELETE OR UPDATE OF shared_grant_id ON connections
    FOR EACH ROW EXECUTE FUNCTION cleanup_unused_shared_oauth_grant();

-- +goose Down
DELETE FROM connections WHERE shared_grant_id IS NOT NULL;
DROP TRIGGER connections_cleanup_shared_grant ON connections;
DROP FUNCTION cleanup_unused_shared_oauth_grant();
ALTER TABLE connections DROP CONSTRAINT connections_one_grant;
ALTER TABLE connections DROP CONSTRAINT connections_shared_grant_service_fk;
ALTER TABLE connections DROP COLUMN shared_grant_id;
DROP TABLE shared_oauth_grants;
