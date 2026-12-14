package worker_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/worker"
)

func TestConfirmationDeliveryThroughRiver(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	enqueue, err := worker.NewConfirmationEnqueuer(pool)
	if err != nil {
		t.Fatal(err)
	}
	const email, password = "river@example.test", "disposable registration password"
	injected := errors.New("force rollback after enqueue")
	err = identity.RegisterAccount(ctx, pool, email, password, time.Now(), func(ctx context.Context, tx pgx.Tx, delivery identity.ConfirmationDelivery, at time.Time) error {
		if err := enqueue(ctx, tx, delivery, at); err != nil {
			return err
		}
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("register rollback: %v", err)
	}
	var users, jobs int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM river_job)`).Scan(&users, &jobs); err != nil || users != 0 || jobs != 0 {
		t.Fatalf("after rollback: users = %d, jobs = %d, err = %v", users, jobs, err)
	}

	// Enqueue before starting any worker. A duplicate registration must not add another job.
	for range 2 {
		if err := identity.RegisterAccount(ctx, pool, email, password, time.Now(), enqueue); err != nil {
			t.Fatal(err)
		}
	}
	var args string
	if err := pool.QueryRow(ctx, `SELECT count(*), coalesce(min(args::text), '') FROM river_job`).Scan(&jobs, &args); err != nil || jobs != 1 {
		t.Fatalf("jobs = %d, err = %v", jobs, err)
	}
	if strings.Contains(args, email) || strings.Contains(args, password) {
		t.Fatal("job payload contains registration data")
	}

	codes := make(chan string, 1)
	var attempts atomic.Int32
	firstCodes := make(chan string, 1)
	firstExpiries := make(chan time.Time, 1)
	mailFailure := errors.New("relay unavailable")
	client, err := worker.NewClient(pool, quiet, [32]byte{1}, func(_ context.Context, recipient, code string, expiresAt time.Time) error {
		if recipient != email || len(code) != 6 {
			return errors.New("unexpected confirmation message")
		}
		if attempts.Add(1) == 1 {
			firstCodes <- code
			firstExpiries <- expiresAt
			return mailFailure
		}
		if attempts.Load() != 2 || code != <-firstCodes || !expiresAt.Equal(<-firstExpiries) {
			return errors.New("confirmation changed on retry")
		}
		select {
		case codes <- code:
			return nil
		default:
			return errors.New("duplicate confirmation send")
		}
	}, engine.Config{}, nil, worker.DefaultMaxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := client.Subscribe(river.EventKindJobFailed, river.EventKindJobCompleted)
	defer unsubscribe()
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.Run(runCtx, client) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	wait := func() *river.Event {
		t.Helper()
		timeout := time.After(15 * time.Second)
		for {
			select {
			case event := <-events:
				if event.Job.Kind == "send_account_confirmation" {
					return event
				}
			case <-timeout:
				t.Fatal("timed out waiting for River")
				return nil
			}
		}
	}
	failed := wait()
	if failed.Kind != river.EventKindJobFailed || failed.Job.ScheduledAt.Before(time.Now().Add(45*time.Second)) {
		t.Fatal("River did not schedule a delayed retry after SMTP failed")
	}
	if _, err := client.JobRetry(ctx, failed.Job.ID); err != nil {
		t.Fatal(err)
	}
	if completed := wait(); completed.Kind != river.EventKindJobCompleted || completed.Job.ID != failed.Job.ID {
		t.Fatal("River did not complete the retried job")
	}
	var code string
	select {
	case code = <-codes:
	default:
		t.Fatal("confirmation job completed without sending a code")
	}
	if err := identity.ConfirmAccount(ctx, pool, email, code, password, time.Now); err != nil {
		t.Fatalf("confirm with delivered code: %v", err)
	}
}

func TestAdoptPendingConfirmationFromPreviousSchema(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, err = pool.Exec(ctx, `
		WITH registered AS (
			INSERT INTO users (email, password_hash) VALUES ('legacy@example.test', 'fixture') RETURNING id
		)
		INSERT INTO account_confirmations (user_id, expires_at, deliver_after)
		SELECT id, now() + interval '30 minutes', now() FROM registered
	`)
	if err != nil {
		t.Fatal(err)
	}
	enqueue, err := worker.NewConfirmationEnqueuer(pool)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := identity.AdoptConfirmationDeliveries(ctx, pool, enqueue); err != nil {
			t.Fatal(err)
		}
	}
	var jobs int
	var claimed bool
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM river_job), delivery_id IS NOT NULL AND deliver_after IS NULL
		FROM account_confirmations
	`).Scan(&jobs, &claimed); err != nil || jobs != 1 || !claimed {
		t.Fatalf("adoption: jobs = %d, claimed = %t, err = %v", jobs, claimed, err)
	}
}
