-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION cleanup_unused_shared_oauth_grant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.shared_grant_id IS NOT NULL AND
       (TG_OP = 'DELETE' OR OLD.shared_grant_id IS DISTINCT FROM NEW.shared_grant_id) THEN
        -- Wait for other connections leaving the same grant to commit before
        -- checking references in the following statement's fresh snapshot.
        PERFORM 1 FROM shared_oauth_grants WHERE id = OLD.shared_grant_id FOR UPDATE;
        DELETE FROM shared_oauth_grants g WHERE g.id = OLD.shared_grant_id
            AND NOT EXISTS (SELECT 1 FROM connections c WHERE c.shared_grant_id = g.id);
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

DELETE FROM shared_oauth_grants g
WHERE NOT EXISTS (SELECT 1 FROM connections c WHERE c.shared_grant_id = g.id);

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION cleanup_unused_shared_oauth_grant() RETURNS trigger LANGUAGE plpgsql AS $$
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
