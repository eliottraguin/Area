package connections

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

// StoreToken encrypts the provider grant before writing it to PostgreSQL.
func StoreToken(ctx context.Context, pool *pgxpool.Pool, key [32]byte, authorization Authorization, service string, token *oauth2.Token) error {
	if token == nil || token.AccessToken == "" {
		return errors.New("missing OAuth access token")
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	userID := authorization.UserID
	aad := []byte(userID + ":" + service)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var sessionID string
		err := tx.QueryRow(ctx, `SELECT s.id::text FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.id = $1 AND s.user_id = $2 AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
			AND u.disabled_at IS NULL FOR SHARE OF s, u`, authorization.SessionID, userID).Scan(&sessionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidState
		}
		if err != nil {
			return err
		}
		stored := *token
		plain, err := json.Marshal(stored)
		if err != nil {
			return errors.New("encode OAuth grant")
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return errors.New("generate OAuth grant nonce")
		}
		ciphertext := append([]byte{1}, nonce...)
		ciphertext = gcm.Seal(ciphertext, nonce, plain, aad)
		var expiresAt any
		if !stored.Expiry.IsZero() {
			expiresAt = stored.Expiry
		}
		_, err = tx.Exec(ctx, `INSERT INTO connections (user_id, service, token_ciphertext, token_expires_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, service) DO UPDATE
			SET token_ciphertext = EXCLUDED.token_ciphertext, token_expires_at = EXCLUDED.token_expires_at, updated_at = now()`,
			userID, service, ciphertext, expiresAt)
		if err != nil {
			return fmt.Errorf("store encrypted OAuth grant: %w", err)
		}
		return nil
	})
}
