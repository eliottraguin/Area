package identity

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DeliverConfirmation processes one pending address. The code only exists in
// memory until SMTP accepts it. A crash before commit leaves the job retryable.
func DeliverConfirmation(ctx context.Context, pool *pgxpool.Pool, now time.Time, send func(context.Context, string, string) error) (bool, error) {
	var worked bool
	var deliveryErr error
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var id, email string
		err := tx.QueryRow(ctx, `
			SELECT c.user_id::text, u.email FROM account_confirmations c JOIN users u ON u.id = c.user_id
			WHERE c.deliver_after <= $1 AND c.expires_at > $1 AND u.disabled_at IS NULL AND u.confirmed_at IS NULL
			ORDER BY c.deliver_after LIMIT 1 FOR UPDATE OF c SKIP LOCKED
		`, now).Scan(&id, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		worked = true
		code, err := newConfirmationCode()
		if err != nil {
			return err
		}
		if deliveryErr = send(ctx, email, code); deliveryErr != nil {
			_, err = tx.Exec(ctx, `UPDATE account_confirmations SET deliver_after = $2 WHERE user_id = $1`, id, now.Add(time.Minute))
			return err
		}
		hash := confirmationHash(id, code)
		_, err = tx.Exec(ctx, `UPDATE account_confirmations SET token_hash = $2, expires_at = $3, deliver_after = NULL WHERE user_id = $1`, id, hash[:], now.Add(confirmationLifetime))
		return err
	})
	return worked, errors.Join(err, deliveryErr)
}

func RunConfirmationDelivery(ctx context.Context, pool *pgxpool.Pool, send func(context.Context, string, string) error, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		worked, err := DeliverConfirmation(ctx, pool, time.Now().UTC(), send)
		if err != nil {
			logger.WarnContext(ctx, "confirmation delivery will retry")
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
