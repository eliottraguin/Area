package connections

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

// SharedIdentity identifies the provider account that owns a rotating grant.
// Its values must come from the provider's authenticated OAuth response.
type SharedIdentity struct {
	Tenant  string
	Subject string
}

// WithSharedIdentity asks the connections module to share one encrypted grant
// between AREA accounts authorized as the same provider identity.
func WithSharedIdentity(token *oauth2.Token, identity SharedIdentity) *oauth2.Token {
	return token.WithExtra(map[string]any{"area_shared_identity": identity})
}

func storeSharedToken(ctx context.Context, tx pgx.Tx, key [32]byte, userID, service string, identity SharedIdentity, token *oauth2.Token) error {
	if strings.TrimSpace(identity.Tenant) == "" || strings.TrimSpace(identity.Subject) == "" {
		return errors.New("missing shared OAuth identity")
	}
	// Always lock the connection before its grant, as AccessToken and
	// Disconnect do. This serializes reconnection with both operations.
	if _, err := tx.Exec(ctx, `INSERT INTO connections(user_id, service) VALUES ($1,$2)
		ON CONFLICT(user_id,service) DO UPDATE SET updated_at=connections.updated_at`, userID, service); err != nil {
		return fmt.Errorf("lock service connection: %w", err)
	}
	var candidate string
	if err := tx.QueryRow(ctx, `SELECT uuidv7()::text`).Scan(&candidate); err != nil {
		return fmt.Errorf("allocate shared OAuth grant: %w", err)
	}
	ciphertext, err := encryptToken(key, candidate, service, token)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shared_oauth_grants(id,service,tenant_id,subject_id,token_ciphertext)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT(service,tenant_id,subject_id) DO NOTHING`,
		candidate, service, identity.Tenant, identity.Subject, ciphertext); err != nil {
		return fmt.Errorf("create shared OAuth grant: %w", err)
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM shared_oauth_grants
		WHERE service=$1 AND tenant_id=$2 AND subject_id=$3 FOR UPDATE`, service, identity.Tenant, identity.Subject).Scan(&id); err != nil {
		return fmt.Errorf("lock shared OAuth grant: %w", err)
	}
	if id != candidate {
		ciphertext, err = encryptToken(key, id, service, token)
		if err != nil {
			return err
		}
	}
	var expiresAt any
	if !token.Expiry.IsZero() {
		expiresAt = token.Expiry
	}
	if _, err := tx.Exec(ctx, `UPDATE shared_oauth_grants SET token_ciphertext=$2, token_expires_at=$3,
		reconnect_required=false, reconnect_reason=NULL, updated_at=now() WHERE id=$1`, id, ciphertext, expiresAt); err != nil {
		return fmt.Errorf("store shared OAuth grant: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE connections SET shared_grant_id=$3, token_ciphertext=NULL, token_expires_at=NULL,
		reconnect_required=false, reconnect_reason=NULL, granted_at=clock_timestamp(), updated_at=now()
		WHERE user_id=$1 AND service=$2`, userID, service, id); err != nil {
		return fmt.Errorf("link shared OAuth grant: %w", err)
	}
	return nil
}

// accessSharedToken is called with the owning connection locked. The shared
// grant lock serializes refreshes even when callers use different AREA accounts.
func accessSharedToken(ctx context.Context, tx pgx.Tx, key [32]byte, id, service string, refresher TokenRefresher, rejected string) (*oauth2.Token, error, error) {
	var ciphertext []byte
	var reconnect bool
	if err := tx.QueryRow(ctx, `SELECT token_ciphertext, reconnect_required FROM shared_oauth_grants
		WHERE id=$1 AND service=$2 FOR UPDATE`, id, service).Scan(&ciphertext, &reconnect); err != nil {
		return nil, nil, fmt.Errorf("load shared OAuth grant: %w", err)
	}
	if reconnect {
		return nil, nil, ErrReconnectRequired
	}
	mark := func(reason string) error {
		_, err := tx.Exec(ctx, `UPDATE shared_oauth_grants SET reconnect_required=true, reconnect_reason=$2, updated_at=now() WHERE id=$1`, id, reason)
		if err != nil {
			return fmt.Errorf("mark shared OAuth grant: %w", err)
		}
		return nil
	}
	save := func(data []byte, expiresAt any) error {
		_, err := tx.Exec(ctx, `UPDATE shared_oauth_grants SET token_ciphertext=$2, token_expires_at=$3, updated_at=now() WHERE id=$1`, id, data, expiresAt)
		if err != nil {
			return fmt.Errorf("store refreshed shared grant: %w", err)
		}
		return nil
	}
	return renewLockedToken(ctx, key, id, service, ciphertext, refresher, rejected, mark, save)
}
