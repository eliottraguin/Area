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

// RegisterAccount records the account and hashed confirmation code together.
// A failed delivery rolls back the registration so that the user can try again.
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
			var accountEmail string
			var storedPasswordHash *string
			var confirmedAt *time.Time
			err = tx.QueryRow(ctx, `
				SELECT id::text, email, password_hash, confirmed_at
				FROM users WHERE lower(email) = lower($1) AND disabled_at IS NULL
				FOR UPDATE
			`, email).Scan(&userID, &accountEmail, &storedPasswordHash, &confirmedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("look up account for confirmation: %w", err)
			}
			if confirmedAt != nil || storedPasswordHash == nil || !passwordMatches(password, *storedPasswordHash) {
				return nil
			}

			var expiresAt time.Time
			err = tx.QueryRow(ctx, `
				SELECT expires_at FROM account_confirmations WHERE user_id = $1 FOR UPDATE
			`, userID).Scan(&expiresAt)
			if err == nil && expiresAt.After(now) {
				return nil
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("look up existing account confirmation: %w", err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM account_confirmations WHERE user_id = $1`, userID); err != nil {
				return fmt.Errorf("remove expired account confirmation: %w", err)
			}
			err = nil
			email = accountEmail
		}
		if err != nil {
			return fmt.Errorf("insert account: %w", err)
		}
		code, err := newConfirmationCode()
		if err != nil {
			return fmt.Errorf("generate account confirmation code: %w", err)
		}
		hash := confirmationHash(userID, code)
		_, err = tx.Exec(ctx, `INSERT INTO account_confirmations (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
			userID, hash[:], now.Add(confirmationLifetime))
		if err != nil {
			return fmt.Errorf("insert account confirmation: %w", err)
		}
		return send(ctx, email, code)
	})
}

func ConfirmAccount(ctx context.Context, pool *pgxpool.Pool, email, code string, now time.Time) error {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return ErrInvalidConfirmation
	}

	invalid := false
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM users
			WHERE lower(email) = lower($1) AND confirmed_at IS NULL AND disabled_at IS NULL
			FOR UPDATE
		`, email).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("look up account for confirmation: %w", err)
		}

		var expectedHash []byte
		var failedAttempts int
		err = tx.QueryRow(ctx, `
			SELECT token_hash, failed_attempts FROM account_confirmations
			WHERE user_id = $1 AND expires_at > $2
			FOR UPDATE
		`, userID, now).Scan(&expectedHash, &failedAttempts)
		if errors.Is(err, pgx.ErrNoRows) {
			invalid = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("look up account confirmation: %w", err)
		}

		actualHash := confirmationHash(userID, code)
		if !isConfirmationCode(code) || subtle.ConstantTimeCompare(expectedHash, actualHash[:]) != 1 {
			invalid = true
			if failedAttempts+1 >= maxConfirmationAttempts {
				if _, err := tx.Exec(ctx, `DELETE FROM account_confirmations WHERE user_id = $1`, userID); err != nil {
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
