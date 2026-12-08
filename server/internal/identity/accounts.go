package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const confirmationLifetime = 30 * time.Minute
const maxConfirmationAttempts = 3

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

// RegisterAccount records the pending delivery in the same transaction as the account.
func RegisterAccount(ctx context.Context, pool *pgxpool.Pool, email, password string, now time.Time) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return ErrInvalidEmail
	}
	if n := utf8.RuneCountInString(password); n < 8 || n > 128 {
		return ErrInvalidPassword
	}
	passwordHash := hashPassword(password)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO users (email, password_hash) VALUES ($1, $2)
			ON CONFLICT (lower(email)) DO UPDATE SET updated_at = users.updated_at
			WHERE users.confirmed_at IS NULL AND users.disabled_at IS NULL
			AND users.password_hash IS NOT NULL RETURNING id::text
		`, email, passwordHash).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reserve account: %w", err)
		}
		result, err := tx.Exec(ctx, `
			INSERT INTO account_confirmations (user_id, expires_at, deliver_after) VALUES ($1, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET token_hash = NULL, failed_attempts = 0,
				expires_at = EXCLUDED.expires_at, deliver_after = EXCLUDED.deliver_after
			WHERE account_confirmations.expires_at <= $3
		`, id, now.Add(confirmationLifetime), now)
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, passwordHash)
		return err
	})
}

func ConfirmAccount(ctx context.Context, pool *pgxpool.Pool, email, code, password string, clock func() time.Time) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return ErrInvalidConfirmation
	}

	invalid := false
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var userID, storedPassword string
		err := tx.QueryRow(ctx, `
			SELECT id::text, password_hash FROM users
			WHERE lower(email) = lower($1) AND confirmed_at IS NULL AND disabled_at IS NULL AND password_hash IS NOT NULL
			FOR UPDATE
		`, email).Scan(&userID, &storedPassword)
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("look up account for confirmation: %w", err)
		}

		var expectedHash []byte
		var failedAttempts int
		var expiresAt time.Time
		err = tx.QueryRow(ctx, `
			SELECT token_hash, failed_attempts, expires_at FROM account_confirmations
			WHERE user_id = $1 AND token_hash IS NOT NULL
			FOR UPDATE
		`, userID).Scan(&expectedHash, &failedAttempts, &expiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("look up account confirmation: %w", err)
		}

		if !clock().Before(expiresAt) {
			invalid = true
			return nil
		}
		actualHash := confirmationHash(userID, code)
		matches := isConfirmationCode(code) && subtle.ConstantTimeCompare(expectedHash, actualHash[:]) == 1 &&
			utf8.RuneCountInString(password) <= 128 && passwordMatches(password, storedPassword)
		now := clock().UTC()
		if !now.Before(expiresAt) {
			invalid = true
			return nil
		}
		if !matches {
			invalid = true
			if failedAttempts+1 >= maxConfirmationAttempts {
				if _, err := tx.Exec(ctx, `UPDATE account_confirmations SET token_hash = NULL WHERE user_id = $1`, userID); err != nil {
					return fmt.Errorf("invalidate account confirmation: %w", err)
				}
				return nil
			}
			if _, err := tx.Exec(ctx, `
				UPDATE account_confirmations SET failed_attempts = failed_attempts + 1 WHERE user_id = $1
			`, userID); err != nil {
				return fmt.Errorf("record failed account confirmation attempt: %w", err)
			}
			return nil
		}

		if _, err := tx.Exec(ctx, `DELETE FROM account_confirmations WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("consume account confirmation: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET confirmed_at = $2, updated_at = $2 WHERE id = $1`, userID, now); err != nil {
			return fmt.Errorf("confirm account: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("confirm account: %w", err)
	}
	if invalid {
		return ErrInvalidConfirmation
	}
	return nil
}

func newConfirmationCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func isConfirmationCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func confirmationHash(userID, code string) [32]byte {
	return sha256.Sum256([]byte(userID + ":" + code))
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
