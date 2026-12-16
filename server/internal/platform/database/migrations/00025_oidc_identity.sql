-- +goose Up
-- provider holds the canonical issuer. Never implicitly trust a legacy
-- label as proof of ownership. Audit any such rows before upgrading.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM external_identities WHERE provider IN ('google', 'accounts.google.com')) THEN
        RAISE EXCEPTION 'Review legacy Google identities and normalize verified issuers before migrating';
    END IF;
END $$;
-- +goose StatementEnd
CREATE UNIQUE INDEX external_identities_user_provider ON external_identities (user_id, provider);

-- Opening the browser trades request_hash for a state and a browser cookie.
CREATE TABLE oidc_flows (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    issuer text NOT NULL,
    intent text NOT NULL CHECK (intent IN ('signin', 'link')),
    session_id uuid REFERENCES sessions(id) ON DELETE CASCADE,
    client text NOT NULL CHECK (client IN ('web', 'native')),
    client_challenge text NOT NULL,
    return_uri text NOT NULL,
    callback_uri text NOT NULL,
    request_hash bytea UNIQUE,
    state_hash bytea UNIQUE,
    browser_proof_hash bytea,
    nonce_hash bytea,
    provider_verifier_ciphertext bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    CHECK ((intent = 'link') = (session_id IS NOT NULL)),
    CHECK ((request_hash IS NULL) <> (state_hash IS NULL))
);
CREATE INDEX oidc_flows_expiry ON oidc_flows (expires_at);
CREATE INDEX oidc_flows_session ON oidc_flows (session_id);

CREATE TABLE oidc_tickets (
    ticket_hash bytea PRIMARY KEY,
    flow_id uuid NOT NULL REFERENCES oidc_flows(id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('exchange', 'choice', 'link')),
    issuer text NOT NULL,
    subject text NOT NULL,
    email text NOT NULL,
    email_verified boolean NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    UNIQUE (flow_id, purpose)
);
CREATE INDEX oidc_tickets_expiry ON oidc_tickets (expires_at);

-- +goose Down
DROP TABLE oidc_tickets;
DROP TABLE oidc_flows;
DROP INDEX external_identities_user_provider;
