-- +goose Up
ALTER TABLE oauth_states ADD COLUMN browser_proof_hash bytea
    CHECK (browser_proof_hash IS NULL OR octet_length(browser_proof_hash) = 32);

-- +goose Down
ALTER TABLE oauth_states DROP COLUMN browser_proof_hash;
