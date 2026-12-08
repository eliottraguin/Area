package worker

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/eliottraguin/area/server/internal/identity"
)

const confirmationQueue = "confirmation"

type confirmationArgs struct {
	UserID     string `json:"user_id"`
	DeliveryID string `json:"delivery_id"`
}

func (confirmationArgs) Kind() string { return "send_account_confirmation" }

func NewConfirmationEnqueuer(pool *pgxpool.Pool) (identity.EnqueueConfirmation, error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return nil, fmt.Errorf("create River producer: %w", err)
	}
	return func(ctx context.Context, tx pgx.Tx, delivery identity.ConfirmationDelivery, scheduledAt time.Time) error {
		_, err := client.InsertTx(ctx, tx, confirmationArgs{UserID: delivery.UserID, DeliveryID: delivery.ID}, &river.InsertOpts{
			Queue: confirmationQueue, MaxAttempts: 31, ScheduledAt: scheduledAt,
		})
		if err != nil {
			return fmt.Errorf("enqueue confirmation mail: %w", err)
		}
		return nil
	}, nil
}

type confirmationWorker struct {
	river.WorkerDefaults[confirmationArgs]
	pool *pgxpool.Pool
	key  [32]byte
	send func(context.Context, string, string, time.Time) error
}

func (*confirmationWorker) NextRetry(*river.Job[confirmationArgs]) time.Time {
	return time.Now().Add(time.Minute)
}

func (w *confirmationWorker) Work(ctx context.Context, job *river.Job[confirmationArgs]) error {
	delivery := identity.ConfirmationDelivery{UserID: job.Args.UserID, ID: job.Args.DeliveryID}
	mac := hmac.New(sha256.New, w.key[:])
	_, _ = mac.Write([]byte(delivery.UserID + ":" + delivery.ID))
	value := binary.BigEndian.Uint64(mac.Sum(nil)) % 1_000_000
	code := fmt.Sprintf("%06d", value)
	return identity.DeliverConfirmation(ctx, w.pool, delivery, code, time.Now, w.send)
}
