package connections

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

// TokenRevoker removes a grant at its provider.
type TokenRevoker interface {
	RevokeToken(context.Context, *oauth2.Token) error
}

// ErrRevocationFailed means a grant could not be revoked at its provider.
var ErrRevocationFailed = errors.New("OAuth grant revocation failed")

// Disconnect invalidates pending callbacks, revokes the grant, then erases it.
// The state and connection row locks serialize this with callbacks and refreshes.
func Disconnect(ctx context.Context, pool *pgxpool.Pool, key *[32]byte, userID, service string, revoker TokenRevoker) error {
	// Once started, finish a bounded revocation even if the client disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM oauth_states o USING sessions s
			WHERE o.session_id = s.id AND s.user_id = $1 AND o.service = $2`, userID, service); err != nil {
			return fmt.Errorf("invalidate OAuth requests: %w", err)
		}
		var ciphertext []byte
		var sharedID *string
		err := tx.QueryRow(ctx, `SELECT token_ciphertext, shared_grant_id::text FROM connections WHERE user_id = $1 AND service = $2 FOR UPDATE`, userID, service).Scan(&ciphertext, &sharedID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("load service connection: %w", err)
		}
		if sharedID != nil {
			var locked string
			if err := tx.QueryRow(ctx, `SELECT id::text FROM shared_oauth_grants WHERE id=$1 FOR UPDATE`, *sharedID).Scan(&locked); err != nil {
				return fmt.Errorf("lock shared OAuth grant: %w", err)
			}
		}
		if len(ciphertext) != 0 {
			if key == nil || revoker == nil {
				return ErrRevocationFailed
			}
			token, err := DecryptToken(*key, userID, service, ciphertext)
			if err != nil {
				return err
			}
			if err := revoker.RevokeToken(ctx, token); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return ErrRevocationFailed
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM connections WHERE user_id = $1 AND service = $2`, userID, service); err != nil {
			return fmt.Errorf("delete service connection: %w", err)
		}
		return nil
	})
}

// ServiceStatus is the last known state of a stored service grant.
type ServiceStatus struct {
	Service           string
	ReconnectRequired bool
	ReconnectReason   *string
}

// ListServices returns the services for which the user has a stored grant.
// It does not expose the grants or contact external providers.
func ListServices(ctx context.Context, pool *pgxpool.Pool, userID string) ([]ServiceStatus, error) {
	rows, err := pool.Query(ctx, `SELECT c.service, COALESCE(g.reconnect_required,c.reconnect_required),
		CASE WHEN g.id IS NOT NULL THEN g.reconnect_reason ELSE c.reconnect_reason END
		FROM connections c LEFT JOIN shared_oauth_grants g ON g.id=c.shared_grant_id
		WHERE c.user_id = $1 AND (c.token_ciphertext IS NOT NULL OR g.id IS NOT NULL) ORDER BY c.service`, userID)
	if err != nil {
		return nil, fmt.Errorf("list service connections: %w", err)
	}
	defer rows.Close()
	services := make([]ServiceStatus, 0)
	for rows.Next() {
		var service ServiceStatus
		if err := rows.Scan(&service.Service, &service.ReconnectRequired, &service.ReconnectReason); err != nil {
			return nil, fmt.Errorf("read service connection: %w", err)
		}
		services = append(services, service)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read service connections: %w", err)
	}
	return services, nil
}
