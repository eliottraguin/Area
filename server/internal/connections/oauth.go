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
	"golang.org/x/oauth2"
)

const (
	stateLifetime              = 10 * time.Minute
	oauthCompletionTimeout     = 10 * time.Second
	oauthFinalizationAllowance = 2 * time.Second
)

// OAuthProvider describes how to start consent for one service.
type OAuthProvider interface {
	ReturnURL() string
	AuthorizationURL(state string) string
}

// OAuthCodeExchanger exchanges an authorization code with a provider.
type OAuthCodeExchanger interface {
	ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error)
}

// Authorization identifies the owner and destination of a consumed request.
type Authorization struct {
	UserID    string
	SessionID string
	ReturnURL string
	stateHash []byte
}

// ErrInvalidState indicates that the authorization request cannot be used.
var ErrInvalidState = errors.New("invalid or expired OAuth state")

// ErrRefreshTokenMissing asks the user to repeat provider consent.
var ErrRefreshTokenMissing = errors.New("OAuth provider did not return a refresh token")

// ErrInsufficientScope indicates that the user granted only some permissions.
var ErrInsufficientScope = errors.New("incomplete OAuth consent")

// ErrCodeExchange means the provider could not exchange an authorization code.
var ErrCodeExchange = errors.New("OAuth code exchange failed")

// CompleteWebConsent keeps the single-use state locked until code exchange and
// grant storage finish, so a concurrent disconnect cannot miss the new grant.
func CompleteWebConsent(ctx context.Context, pool *pgxpool.Pool, key [32]byte, exchanger OAuthCodeExchanger, state, proof, service string, code *string) (Authorization, string, error) {
	// A browser may close after the provider issues a grant. Finish the bounded
	// exchange and persistence even if the HTTP request is cancelled.
	deadline := time.Now().Add(oauthCompletionTimeout)
	ctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancel()
	var authorization Authorization
	var result string
	var exchangeErr error
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		authorization, err = consumeWebAuthorization(ctx, tx, state, proof, service)
		if err != nil {
			return err
		}
		var sessionID string
		err = tx.QueryRow(ctx, `SELECT s.id::text FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.id = $1 AND s.user_id = $2 AND s.revoked_at IS NULL
			AND s.expires_at > clock_timestamp() AND u.disabled_at IS NULL FOR SHARE OF s, u`,
			authorization.SessionID, authorization.UserID).Scan(&sessionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidState
		}
		if err != nil {
			return err
		}
		if code == nil {
			result = "denied"
			return nil
		}
		// Stop waiting for the provider before the transaction deadline so the
		// consumed state can still be committed while its locks are held.
		exchangeCtx, cancelExchange := context.WithDeadline(ctx, deadline.Add(-oauthFinalizationAllowance))
		token, err := exchanger.ExchangeCode(exchangeCtx, state, *code)
		cancelExchange()
		if errors.Is(err, ErrInsufficientScope) {
			result = "insufficient_scope"
			return nil // Consume the state without replacing any existing grant.
		}
		if errors.Is(err, ErrRefreshTokenMissing) {
			result = "reconnect_required"
			return nil
		}
		if err != nil {
			exchangeErr = ErrCodeExchange
			return nil // Commit the consumed state even when the exchange fails.
		}
		if err := storeToken(ctx, tx, key, authorization, service, token, true); err != nil {
			return err
		}
		result = "connected"
		return nil
	})
	if err != nil {
		return Authorization{}, "", err
	}
	return authorization, result, exchangeErr
}

// CreateState binds a new authorization request to an active AREA session.
// The session token and state are never stored in clear text.
func CreateState(ctx context.Context, pool *pgxpool.Pool, sessionToken, service string) (string, error) {
	return CreateStateForReturn(ctx, pool, sessionToken, service, "")
}

// CreateStateForReturn also records the validated client return URL.
func CreateStateForReturn(ctx context.Context, pool *pgxpool.Pool, sessionToken, service, returnURL string) (string, error) {
	return createState(ctx, pool, sessionToken, service, returnURL, nil)
}

// CreateWebState creates a separate browser proof for the OAuth callback.
func CreateWebState(ctx context.Context, pool *pgxpool.Pool, sessionToken, service, returnURL string) (string, string, error) {
	var proofBytes [32]byte
	if _, err := rand.Read(proofBytes[:]); err != nil {
		return "", "", fmt.Errorf("generate browser proof: %w", err)
	}
	proof := base64.RawURLEncoding.EncodeToString(proofBytes[:])
	hash := sha256.Sum256([]byte(proof))
	state, err := createState(ctx, pool, sessionToken, service, returnURL, hash[:])
	return state, proof, err
}

func createState(ctx context.Context, pool *pgxpool.Pool, sessionToken, service, returnURL string, browserProofHash []byte) (string, error) {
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
		INSERT INTO oauth_states (state_hash, session_id, service, expires_at, return_url, browser_proof_hash)
		SELECT $1, s.id, $3, clock_timestamp() + $4::interval, $5, $6
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $2 AND s.revoked_at IS NULL
		  AND s.expires_at > clock_timestamp() AND u.disabled_at IS NULL
		RETURNING session_id::text
	`, stateHash[:], sessionHash[:], service, stateLifetime.String(), returnURL, browserProofHash).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidState
	}
	if err != nil {
		return "", fmt.Errorf("store OAuth state: %w", err)
	}
	return state, nil
}

// ConsumeWebAuthorization binds a callback to the browser that started it.
func ConsumeWebAuthorization(ctx context.Context, pool *pgxpool.Pool, state, browserProof, service string) (Authorization, error) {
	return consumeWebAuthorization(ctx, pool, state, browserProof, service)
}

type rowQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func consumeWebAuthorization(ctx context.Context, db rowQueryer, state, browserProof, service string) (Authorization, error) {
	stateBytes, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(stateBytes) != 32 || base64.RawURLEncoding.EncodeToString(stateBytes) != state {
		return Authorization{}, ErrInvalidState
	}
	proofBytes, err := base64.RawURLEncoding.DecodeString(browserProof)
	if err != nil || len(proofBytes) != 32 || base64.RawURLEncoding.EncodeToString(proofBytes) != browserProof || service == "" {
		return Authorization{}, ErrInvalidState
	}
	stateHash := sha256.Sum256([]byte(state))
	proofHash := sha256.Sum256([]byte(browserProof))
	var authorization Authorization
	err = db.QueryRow(ctx, `
		UPDATE oauth_states o SET consumed_at = clock_timestamp() FROM sessions s, users u
		WHERE o.state_hash = $1 AND o.browser_proof_hash = $2 AND o.service = $3
		  AND o.session_id = s.id AND s.user_id = u.id AND u.disabled_at IS NULL
		  AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
		  AND o.expires_at > clock_timestamp() AND o.consumed_at IS NULL
		RETURNING s.user_id::text, s.id::text, o.return_url
	`, stateHash[:], proofHash[:], service).Scan(&authorization.UserID, &authorization.SessionID, &authorization.ReturnURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return Authorization{}, ErrInvalidState
	}
	if err != nil {
		return Authorization{}, fmt.Errorf("consume web OAuth state: %w", err)
	}
	authorization.stateHash = stateHash[:]
	return authorization, nil
}

// ConsumeState verifies and consumes a state for the originating session and
// service. Concurrent callbacks can consume the same state only once.
func ConsumeState(ctx context.Context, pool *pgxpool.Pool, state, sessionToken, service string) (string, error) {
	authorization, err := ConsumeAuthorization(ctx, pool, state, sessionToken, service)
	return authorization.UserID, err
}

// ConsumeAuthorization atomically validates and consumes the request.
func ConsumeAuthorization(ctx context.Context, pool *pgxpool.Pool, state, sessionToken, service string) (Authorization, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != state || sessionToken == "" || strings.TrimSpace(service) == "" {
		return Authorization{}, ErrInvalidState
	}
	stateHash := sha256.Sum256([]byte(state))
	sessionHash := sha256.Sum256([]byte(sessionToken))
	var authorization Authorization
	err = pool.QueryRow(ctx, `
		UPDATE oauth_states o SET consumed_at = clock_timestamp() FROM sessions s, users u
		WHERE o.state_hash = $1 AND o.service = $2 AND o.session_id = s.id
		  AND s.token_hash = $3 AND s.user_id = u.id AND u.disabled_at IS NULL
		  AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
		  AND o.expires_at > clock_timestamp() AND o.consumed_at IS NULL
		RETURNING s.user_id::text, s.id::text, o.return_url
	`, stateHash[:], service, sessionHash[:]).Scan(&authorization.UserID, &authorization.SessionID, &authorization.ReturnURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return Authorization{}, ErrInvalidState
	}
	if err != nil {
		return Authorization{}, fmt.Errorf("consume OAuth state: %w", err)
	}
	authorization.stateHash = stateHash[:]
	return authorization, nil
}
