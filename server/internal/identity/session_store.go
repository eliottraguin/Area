package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const sessionLifetime = 24 * time.Hour

type AuthenticatedSession struct {
	Account   Account
	Token     string
	ExpiresAt time.Time
}

func CreateSession(ctx context.Context, pool *pgxpool.Pool, email, password string, now time.Time) (AuthenticatedSession, error) {
	account, err := verifyCredentials(ctx, pool, email, password)
	if err != nil {
		return AuthenticatedSession{}, err
	}
	return issueSession(ctx, pool, account, now)
}

type sessionExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// issueSession can participate in the transaction that creates an OIDC account.
func issueSession(ctx context.Context, db sessionExecutor, account Account, now time.Time) (AuthenticatedSession, error) {
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	expiresAt := now.Add(sessionLifetime)
	_, err := db.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		account.ID, hash[:], expiresAt)
	if err != nil {
		return AuthenticatedSession{}, fmt.Errorf("insert session: %w", err)
	}
	return AuthenticatedSession{Account: account, Token: token, ExpiresAt: expiresAt}, nil
}

func RevokeSession(ctx context.Context, pool *pgxpool.Pool, token string, now time.Time) error {
	hash := sha256.Sum256([]byte(token))
	result, err := pool.Exec(ctx, `UPDATE sessions SET revoked_at = $2 WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > $2`,
		hash[:], now)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrInvalidSession
	}
	return nil
}

func FindSession(ctx context.Context, pool *pgxpool.Pool, tokenHash []byte) (string, Session, error) {
	const query = `
		SELECT sessions.user_id::text, sessions.expires_at, sessions.revoked_at
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = $1 AND users.disabled_at IS NULL
	`

	var userID string
	var session Session

	err := pool.QueryRow(ctx, query, tokenHash).
		Scan(&userID, &session.ExpiresAt, &session.RevokedAt)
	if err != nil {
		return "", Session{}, err
	}

	return userID, session, nil
}
