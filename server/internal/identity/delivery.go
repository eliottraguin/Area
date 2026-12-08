package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ConfirmationDelivery identifies one registration's delivery without any secrets.
type ConfirmationDelivery struct {
	UserID string
	ID     string
}

type EnqueueConfirmation func(context.Context, pgx.Tx, ConfirmationDelivery, time.Time) error

// DeliverConfirmation commits the code hash before contacting SMTP. A retry
// uses the same code and expiry even if SMTP already accepted the first mail.
func DeliverConfirmation(ctx context.Context, pool *pgxpool.Pool, delivery ConfirmationDelivery, code string, clock func() time.Time, send func(context.Context, string, string, time.Time) error) error {
	hash := confirmationHash(delivery.UserID, code)
	var email string
	var expiresAt time.Time
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var recipient string
		var storedHash []byte
		err := tx.QueryRow(ctx, `
			SELECT u.email, c.expires_at, c.token_hash FROM account_confirmations c JOIN users u ON u.id = c.user_id
			WHERE c.user_id = $1 AND c.delivery_id = $2
				AND u.disabled_at IS NULL AND u.confirmed_at IS NULL
			FOR UPDATE OF c
		`, delivery.UserID, delivery.ID).Scan(&recipient, &expiresAt, &storedHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		now := clock().UTC()
		if !now.Before(expiresAt) {
			return nil
		}
		if storedHash == nil {
			if err := tx.QueryRow(ctx, `
				UPDATE account_confirmations SET token_hash = $2, expires_at = $3 WHERE user_id = $1
				RETURNING expires_at
			`, delivery.UserID, hash[:], now.Add(confirmationLifetime)).Scan(&expiresAt); err != nil {
				return err
			}
		} else if subtle.ConstantTimeCompare(storedHash, hash[:]) != 1 {
			return errors.New("confirmation delivery key changed")
		}
		email = recipient
		return nil
	})
	if err != nil || email == "" {
		return err
	}
	if err := send(ctx, email, code, expiresAt); err != nil {
		// River records job errors. Keep relay replies and addresses out of the queue.
		return errors.New("confirmation mail delivery failed")
	}
	_, err = pool.Exec(ctx, `
		UPDATE account_confirmations SET delivery_id = NULL WHERE user_id = $1 AND delivery_id = $2
	`, delivery.UserID, delivery.ID)
	return err
}

// AdoptConfirmationDeliveries moves pending work from the old polling loop
// into River on worker startup. Each claim and enqueue commit together.
func AdoptConfirmationDeliveries(ctx context.Context, pool *pgxpool.Pool, enqueue EnqueueConfirmation) error {
	for {
		var adopted bool
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			delivery := ConfirmationDelivery{ID: uuid.NewString()}
			var scheduledAt time.Time
			err := tx.QueryRow(ctx, `
				SELECT user_id::text, deliver_after FROM account_confirmations
				WHERE deliver_after IS NOT NULL AND token_hash IS NULL AND expires_at > now()
				ORDER BY deliver_after LIMIT 1 FOR UPDATE
			`).Scan(&delivery.UserID, &scheduledAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE account_confirmations SET delivery_id = $2, deliver_after = NULL WHERE user_id = $1
			`, delivery.UserID, delivery.ID); err != nil {
				return err
			}
			adopted = true
			return enqueue(ctx, tx, delivery, scheduledAt)
		})
		if err != nil || !adopted {
			return err
		}
	}
}
