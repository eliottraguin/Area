package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const confirmationLifetime = 24 * time.Hour

var (
	ErrInvalidEmail        = errors.New("invalid email")
	ErrInvalidPassword     = errors.New("password must contain 8 to 128 characters")
	ErrInvalidConfirmation = errors.New("invalid account confirmation")
	ErrInvalidCredentials  = errors.New("invalid credentials")
)

type Account struct {
	ID    string
	Email string
}

// RegisterAccount records the account and hashed token together. A failed
// delivery rolls back the registration so that the user can try again.
func RegisterAccount(ctx context.Context, pool *pgxpool.Pool, email, password string, now time.Time, send func(context.Context, string, string) error) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return ErrInvalidEmail
	}
	if n := utf8.RuneCountInString(password); n < 8 || n > 128 {
		return ErrInvalidPassword
	}
	passwordHash := hashPassword(password)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `
			INSERT INTO users (email, password_hash) VALUES ($1, $2)
			ON CONFLICT (lower(email)) DO NOTHING RETURNING id::text
		`, email, passwordHash).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert account: %w", err)
		}
		token := rand.Text()
		hash := sha256.Sum256([]byte(token))
		_, err = tx.Exec(ctx, `INSERT INTO account_confirmations (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			userID, hash[:], now.Add(confirmationLifetime))
		if err != nil {
			return fmt.Errorf("insert account confirmation: %w", err)
		}
		return send(ctx, email, token)
	})
}

func ConfirmAccount(ctx context.Context, pool *pgxpool.Pool, token string, now time.Time) error {
	if token == "" {
		return ErrInvalidConfirmation
	}
	hash := sha256.Sum256([]byte(token))
	result, err := pool.Exec(ctx, `
		WITH consumed AS (
			DELETE FROM account_confirmations
			WHERE token_hash = $1 AND expires_at > $2
			RETURNING user_id
		)
		UPDATE users SET confirmed_at = $2, updated_at = $2
		FROM consumed WHERE users.id = consumed.user_id
	`, hash[:], now)
	if err != nil {
		return fmt.Errorf("confirm account: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrInvalidConfirmation
	}
	return nil
}

func GetAccount(ctx context.Context, pool *pgxpool.Pool, userID string) (Account, error) {
	var account Account
	err := pool.QueryRow(ctx, `SELECT id::text, email FROM users WHERE id = $1 AND disabled_at IS NULL`, userID).
		Scan(&account.ID, &account.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrInvalidSession
	}
	return account, err
}

func verifyCredentials(ctx context.Context, pool *pgxpool.Pool, email, password string) (Account, error) {
	if len(email) > 254 || utf8.RuneCountInString(password) > 128 {
		return Account{}, ErrInvalidCredentials
	}
	var account Account
	var hash *string
	var confirmedAt, disabledAt *time.Time
	err := pool.QueryRow(ctx, `
		SELECT id::text, email, password_hash, confirmed_at, disabled_at
		FROM users WHERE lower(email) = lower($1)
	`, email).Scan(&account.ID, &account.Email, &hash, &confirmedAt, &disabledAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Account{}, fmt.Errorf("look up account: %w", err)
	}
	if hash == nil {
		// Match the cost of checking an existing password for an unknown account.
		derivePasswordKey(password, make([]byte, 16))
		return Account{}, ErrInvalidCredentials
	}
	if !passwordMatches(password, *hash) || confirmedAt == nil || disabledAt != nil {
		return Account{}, ErrInvalidCredentials
	}
	return account, nil
}
