// Package connections manages users' authorizations for external services.
package connections

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const stateLifetime = 10 * time.Minute

// OAuthProvider describes how to start consent for one service.
type OAuthProvider struct {
	ReturnURL        string
	AuthorizationURL func(state string) string
}

// ErrInvalidState indicates that the authorization request cannot be used.
var ErrInvalidState = errors.New("invalid or expired OAuth state")

// CreateState binds a new authorization request to an active AREA session.
// The session token and state are never stored in clear text.
func CreateState(ctx context.Context, pool *pgxpool.Pool, sessionToken, service string) (string, error) {
	return CreateStateForReturn(ctx, pool, sessionToken, service, "")
}

// CreateStateForReturn also records the validated client return URL.
func CreateStateForReturn(ctx context.Context, pool *pgxpool.Pool, sessionToken, service, returnURL string) (string, error) {
	if sessionToken == "" || strings.TrimSpace(service) == "" {
		return "", ErrInvalidState
	}
	var randomBytes [32]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return "", fmt.Errorf("generate OAuth state: %w", err)
	}

	state := base64.RawURLEncoding.EncodeToString(randomBytes[:])
	stateHash := sha256.Sum256([]byte(state))
	sessionHash := sha256.Sum256([]byte(sessionToken))
	if _, err := pool.Exec(ctx, `DELETE FROM oauth_states WHERE expires_at <= clock_timestamp()`); err != nil {
		return "", fmt.Errorf("remove expired OAuth states: %w", err)
	}
	var sessionID string
	err := pool.QueryRow(ctx, `
		INSERT INTO oauth_states (state_hash, session_id, service, expires_at, return_url)
		SELECT $1, s.id, $3, clock_timestamp() + $4::interval, $5
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $2 AND s.revoked_at IS NULL
		  AND s.expires_at > clock_timestamp() AND u.disabled_at IS NULL
		RETURNING session_id::text
	`, stateHash[:], sessionHash[:], service, stateLifetime.String(), returnURL).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidState
	}
	if err != nil {
		return "", fmt.Errorf("store OAuth state: %w", err)
	}
	return state, nil
}

// ConsumeState verifies and consumes a state for the originating session and
// service. Concurrent callbacks can consume the same state only once.
func ConsumeState(ctx context.Context, pool *pgxpool.Pool, state, sessionToken, service string) (string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != state || sessionToken == "" || strings.TrimSpace(service) == "" {
		return "", ErrInvalidState
	}
	stateHash := sha256.Sum256([]byte(state))
	sessionHash := sha256.Sum256([]byte(sessionToken))
	var userID string
	err = pool.QueryRow(ctx, `
		DELETE FROM oauth_states o USING sessions s, users u
		WHERE o.state_hash = $1 AND o.service = $2 AND o.session_id = s.id
		  AND s.token_hash = $3 AND s.user_id = u.id AND u.disabled_at IS NULL
		  AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
		  AND o.expires_at > clock_timestamp()
		RETURNING s.user_id::text
	`, stateHash[:], service, sessionHash[:]).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidState
	}
	if err != nil {
		return "", fmt.Errorf("consume OAuth state: %w", err)
	}
	return userID, nil
}
