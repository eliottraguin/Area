package connections

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

const tokenFormatVersion byte = 1

// TokenRefresher is implemented by services supporting OAuth token renewal.
type TokenRefresher interface {
	RefreshToken(context.Context, *oauth2.Token) (*oauth2.Token, error)
}

var (
	ErrConnectionNotFound = errors.New("service connection not found")
	ErrTokenRefresh       = errors.New("OAuth token refresh failed")
	ErrReconnectRequired  = errors.New("service reconnection required")
)

// AccessToken returns a usable token for a user's service connection. Refreshes
// are serialized with reconnections and other refreshes using a database row
// lock. Provider errors are not returned because they may contain secrets.
func AccessToken(ctx context.Context, pool *pgxpool.Pool, key [32]byte, userID, service string, refresher TokenRefresher) (*oauth2.Token, error) {
	return accessToken(ctx, pool, key, userID, service, refresher, "")
}

// RefreshRejected refreshes only if the rejected token is still current.
// A concurrent reconnection or refresh is returned without invalidating it.
func RefreshRejected(ctx context.Context, pool *pgxpool.Pool, key [32]byte, userID, service, rejected string, refresher TokenRefresher) (*oauth2.Token, error) {
	return accessToken(ctx, pool, key, userID, service, refresher, rejected)
}

func accessToken(ctx context.Context, pool *pgxpool.Pool, key [32]byte, userID, service string, refresher TokenRefresher, rejected string) (*oauth2.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var result *oauth2.Token
	var permanentError error
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var ciphertext []byte
		var reconnectRequired bool
		err := tx.QueryRow(ctx, `SELECT c.token_ciphertext, c.reconnect_required FROM connections c JOIN users u ON u.id = c.user_id
			WHERE c.user_id = $1 AND c.service = $2 AND u.disabled_at IS NULL
			FOR UPDATE OF c FOR SHARE OF u`, userID, service).Scan(&ciphertext, &reconnectRequired)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(ciphertext) == 0) {
			return ErrConnectionNotFound
		}
		if err != nil {
			return fmt.Errorf("load OAuth grant: %w", err)
		}
		if reconnectRequired {
			return ErrReconnectRequired
		}
		token, err := DecryptToken(key, userID, service, ciphertext)
		if err != nil {
			return err
		}
		if token.Valid() && (rejected == "" || token.AccessToken != rejected) {
			result = token
			return nil
		}
		if token.RefreshToken == "" {
			if _, err := tx.Exec(ctx, `UPDATE connections SET reconnect_required = true, reconnect_reason = 'grant_expired', updated_at = now() WHERE user_id = $1 AND service = $2`, userID, service); err != nil {
				return fmt.Errorf("mark expired OAuth grant: %w", err)
			}
			permanentError = ErrReconnectRequired
			return nil
		}
		if refresher == nil {
			return ErrTokenRefresh
		}
		if rejected != "" && token.AccessToken == rejected {
			// oauth2.TokenSource otherwise returns an unexpired but rejected token.
			token.Expiry = time.Unix(1, 0)
		}
		refreshed, err := refresher.RefreshToken(ctx, token)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var retrieveErr *oauth2.RetrieveError
		if errors.Is(err, ErrReconnectRequired) || (errors.As(err, &retrieveErr) && retrieveErr.ErrorCode == "invalid_grant") {
			if _, err := tx.Exec(ctx, `UPDATE connections SET reconnect_required = true, reconnect_reason = 'grant_invalid', updated_at = now() WHERE user_id = $1 AND service = $2`, userID, service); err != nil {
				return fmt.Errorf("mark invalid OAuth grant: %w", err)
			}
			permanentError = ErrReconnectRequired
			return nil
		}
		if err != nil || refreshed == nil || !refreshed.Valid() {
			return ErrTokenRefresh
		}
		// Some providers omit the unchanged refresh token in a refresh response.
		if refreshed.RefreshToken == "" {
			refreshed.RefreshToken = token.RefreshToken
		}
		ciphertext, err = encryptToken(key, userID, service, refreshed)
		if err != nil {
			return err
		}
		var expiresAt any
		if !refreshed.Expiry.IsZero() {
			expiresAt = refreshed.Expiry
		}
		if _, err := tx.Exec(ctx, `UPDATE connections SET token_ciphertext = $3, token_expires_at = $4, updated_at = now() WHERE user_id = $1 AND service = $2`, userID, service, ciphertext, expiresAt); err != nil {
			return fmt.Errorf("store refreshed OAuth grant: %w", err)
		}
		result = refreshed
		return nil
	})
	if err != nil {
		return nil, err
	}
	if permanentError != nil {
		return nil, permanentError
	}
	return result, nil
}

func encryptToken(key [32]byte, userID, service string, token *oauth2.Token) ([]byte, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// #nosec G117 -- The serialized grant stays in memory and is encrypted before persistence.
	plain, err := json.Marshal(token)
	if err != nil {
		return nil, errors.New("encode OAuth grant")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New("generate OAuth grant nonce")
	}
	ciphertext := append([]byte{tokenFormatVersion}, nonce...)
	return gcm.Seal(ciphertext, nonce, plain, []byte(userID+":"+service)), nil
}

// DecryptToken opens a stored grant for its owner and service. The key must be
// the same stable key used when the grant was stored.
func DecryptToken(key [32]byte, userID, service string, ciphertext []byte) (*oauth2.Token, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < 1+gcm.NonceSize()+gcm.Overhead() || ciphertext[0] != tokenFormatVersion {
		return nil, errors.New("invalid encrypted OAuth grant")
	}
	nonce := ciphertext[1 : 1+gcm.NonceSize()]
	plain, err := gcm.Open(nil, nonce, ciphertext[1+gcm.NonceSize():], []byte(userID+":"+service))
	if err != nil {
		return nil, errors.New("decrypt OAuth grant")
	}
	var token oauth2.Token
	if err := json.Unmarshal(plain, &token); err != nil || token.AccessToken == "" {
		return nil, errors.New("decode OAuth grant")
	}
	return &token, nil
}

// StoreToken encrypts the provider grant before writing it to PostgreSQL.
func StoreToken(ctx context.Context, pool *pgxpool.Pool, key [32]byte, authorization Authorization, service string, token *oauth2.Token) error {
	if token == nil || token.AccessToken == "" {
		return errors.New("missing OAuth access token")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return storeToken(ctx, tx, key, authorization, service, token, false)
	})
}

func storeToken(ctx context.Context, tx pgx.Tx, key [32]byte, authorization Authorization, service string, token *oauth2.Token, sessionLocked bool) error {
	if token == nil || token.AccessToken == "" {
		return errors.New("missing OAuth access token")
	}
	userID := authorization.UserID
	var err error
	if !sessionLocked {
		var sessionID string
		err = tx.QueryRow(ctx, `SELECT s.id::text FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.id = $1 AND s.user_id = $2 AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
			AND u.disabled_at IS NULL FOR SHARE OF s, u`, authorization.SessionID, userID).Scan(&sessionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidState
		}
		if err != nil {
			return err
		}
	}
	if authorization.stateHash != nil {
		var state []byte
		err = tx.QueryRow(ctx, `DELETE FROM oauth_states WHERE state_hash = $1 AND session_id = $2
				AND service = $3 AND consumed_at IS NOT NULL RETURNING state_hash`,
			authorization.stateHash, authorization.SessionID, service).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidState
		}
		if err != nil {
			return fmt.Errorf("finalize OAuth state: %w", err)
		}
	}
	ciphertext, err := encryptToken(key, userID, service, token)
	if err != nil {
		return err
	}
	var expiresAt any
	if !token.Expiry.IsZero() {
		expiresAt = token.Expiry
	}
	_, err = tx.Exec(ctx, `INSERT INTO connections (user_id, service, token_ciphertext, token_expires_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, service) DO UPDATE
			SET token_ciphertext = EXCLUDED.token_ciphertext, token_expires_at = EXCLUDED.token_expires_at,
			    reconnect_required = false, reconnect_reason = NULL, granted_at = clock_timestamp(), updated_at = now()`,
		userID, service, ciphertext, expiresAt)
	if err != nil {
		return fmt.Errorf("store encrypted OAuth grant: %w", err)
	}
	return nil
}

// RejectToken records an explicit provider rejection. A concurrent refresh or
// reconnection must not be invalidated by a late response to the old token.
func RejectToken(ctx context.Context, pool *pgxpool.Pool, key [32]byte, userID, service, rejected string) error {
	var ciphertext []byte
	err := pool.QueryRow(ctx, `SELECT token_ciphertext FROM connections
		WHERE user_id=$1 AND service=$2 AND NOT reconnect_required`, userID, service).Scan(&ciphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	current, err := DecryptToken(key, userID, service, ciphertext)
	if err != nil || current.AccessToken != rejected {
		return err
	}
	_, err = pool.Exec(ctx, `UPDATE connections SET reconnect_required=true, reconnect_reason='grant_invalid', updated_at=now()
		WHERE user_id=$1 AND service=$2 AND token_ciphertext=$3 AND NOT reconnect_required`, userID, service, ciphertext)
	return err
}
