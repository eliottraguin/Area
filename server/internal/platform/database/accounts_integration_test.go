package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliottraguin/area/server/internal/identity"
)

func TestLocalAccountLifecycle(t *testing.T) {
	_, owner, app := migrated(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	const email, password = "case@example.test", "a test password"

	var delivery identity.ConfirmationDelivery
	enqueue := func(_ context.Context, _ pgx.Tx, job identity.ConfirmationDelivery, _ time.Time) error {
		delivery = job
		return nil
	}
	var code string
	var deliveries int
	send := func(_ context.Context, address, confirmation string, _ time.Time) error {
		if address != email || confirmation == "" {
			t.Fatal("expected a confirmation code for the registered address")
		}
		deliveries++
		code = confirmation
		return nil
	}
	if err := identity.RegisterAccount(ctx, app, email, password, now, enqueue); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := identity.RegisterAccount(ctx, app, "CASE@example.test", "another password", now, enqueue); err != nil {
		t.Fatalf("duplicate registration: %v", err)
	}
	if err := identity.DeliverConfirmation(ctx, app, delivery, "641302", func() time.Time { return now }, send); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if deliveries != 1 {
		t.Fatalf("delivered %d confirmations, want 1", deliveries)
	}
	if stored := scalar[string](t, owner, `SELECT password_hash FROM users WHERE email = $1`, email); stored == password || stored == "" {
		t.Fatal("expected a stored password hash")
	}
	if _, err := identity.CreateSession(ctx, app, email, password, now); !errors.Is(err, identity.ErrInvalidCredentials) {
		t.Fatalf("unconfirmed login: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, "unknown@example.test", "000000", password, func() time.Time { return now }); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("unknown confirmation: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, password, func() time.Time { return now }); err != nil {
		t.Fatalf("confirm account: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, password, func() time.Time { return now }); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("reused confirmation: %v", err)
	}
	if _, err := identity.CreateSession(ctx, app, email, "wrong password", now); !errors.Is(err, identity.ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := identity.CreateSession(ctx, app, "unknown@example.test", password, now); !errors.Is(err, identity.ErrInvalidCredentials) {
		t.Fatalf("unknown account: %v", err)
	}
	session, err := identity.CreateSession(ctx, app, "CASE@example.test", password, now)
	if err != nil || session.Token == "" || session.Account.Email != email {
		t.Fatalf("confirmed login failed: %v", err)
	}
	userID, err := identity.ValidateSession(ctx, app, session.Token, now)
	if err != nil || userID != session.Account.ID {
		t.Fatalf("validate: got user %q, error %v", userID, err)
	}
	if err := identity.RevokeSession(ctx, app, session.Token, now); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := identity.ValidateSession(ctx, app, session.Token, now); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("validate after logout: %v", err)
	}
}

func TestExpiredAccountConfirmation(t *testing.T) {
	_, _, app := migrated(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var delivery identity.ConfirmationDelivery
	enqueue := func(_ context.Context, _ pgx.Tx, job identity.ConfirmationDelivery, _ time.Time) error {
		delivery = job
		return nil
	}
	var code string
	const email, first, second = "expired@example.test", "first password", "second password"
	send := func(_ context.Context, _, confirmation string, _ time.Time) error { code = confirmation; return nil }
	register := func(at time.Time, password string) {
		t.Helper()
		if err := identity.RegisterAccount(ctx, app, email, password, at, enqueue); err != nil {
			t.Fatal(err)
		}
	}
	deliver := func(at time.Time) {
		t.Helper()
		if err := identity.DeliverConfirmation(ctx, app, delivery, "641302", func() time.Time { return at }, send); err != nil {
			t.Fatalf("deliver: %v", err)
		}
	}
	register(now, first)
	offline := errors.New("relay unavailable")
	if err := identity.DeliverConfirmation(ctx, app, delivery, "641302", func() time.Time { return now }, func(context.Context, string, string, time.Time) error { return offline }); err == nil || errors.Is(err, offline) {
		t.Fatalf("SMTP failure: %v", err)
	}
	now = now.Add(time.Minute)
	deliver(now)
	register(now, second)
	for range 3 {
		if err := identity.ConfirmAccount(ctx, app, email, code, second, func() time.Time { return now }); !errors.Is(err, identity.ErrInvalidConfirmation) {
			t.Fatalf("mismatched registration: %v", err)
		}
	}
	if got := scalar[int](t, app, `SELECT failed_attempts FROM account_confirmations`); got != 0 {
		t.Fatalf("failed attempts after wrong passwords: %d", got)
	}
	for range 3 {
		if err := identity.ConfirmAccount(ctx, app, email, "000000", first, func() time.Time { return now }); !errors.Is(err, identity.ErrInvalidConfirmation) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, first, func() time.Time { return now }); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("invalidated code: %v", err)
	}
	now = now.Add(30 * time.Minute)
	register(now, second)
	deliver(now)
	if err := identity.ConfirmAccount(ctx, app, email, code, second, func() time.Time { return now.Add(30 * time.Minute) }); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("expired code: %v", err)
	}
	clockCalls := 0
	expireDuringConfirmation := func() time.Time {
		clockCalls++
		if clockCalls == 1 {
			return now.Add(29 * time.Minute)
		}
		return now.Add(30 * time.Minute)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, second, expireDuringConfirmation); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("code that expired before consumption: %v", err)
	}

	now = now.Add(30 * time.Minute)
	register(now, second)
	deliver(now)
	if err := identity.ConfirmAccount(ctx, app, email, code, second, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	if _, err := identity.CreateSession(ctx, app, email, first, now); !errors.Is(err, identity.ErrInvalidCredentials) {
		t.Fatalf("superseded password: %v", err)
	}
}

func TestConfirmationRemainsUsableIfDeliveryAcknowledgementFails(t *testing.T) {
	_, _, app := migrated(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	const email, password, code = "accepted@example.test", "a disposable password", "641302"
	var delivery identity.ConfirmationDelivery
	enqueue := func(_ context.Context, _ pgx.Tx, job identity.ConfirmationDelivery, _ time.Time) error {
		delivery = job
		return nil
	}
	if err := identity.RegisterAccount(ctx, app, email, password, now, enqueue); err != nil {
		t.Fatal(err)
	}
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	var initialExpiry time.Time
	err := identity.DeliverConfirmation(first, app, delivery, code, func() time.Time { return now },
		func(ctx context.Context, address, sentCode string, expiresAt time.Time) error {
			if address != email || sentCode != code {
				t.Fatal("wrong confirmation message")
			}
			initialExpiry = expiresAt
			// While the relay call is in progress, another session must be
			// able to lock the row and see the precommitted confirmation.
			var userID string
			if err := app.QueryRow(ctx, `
				SELECT user_id::text FROM account_confirmations WHERE token_hash IS NOT NULL FOR UPDATE NOWAIT
			`).Scan(&userID); err != nil || userID != delivery.UserID {
				t.Fatalf("confirmation locked during SMTP: %v", err)
			}
			cancel() // SMTP accepted the message, but the acknowledgement cannot commit.
			return nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("delivery acknowledgement: %v", err)
	}

	later := now.Add(time.Minute)
	err = identity.DeliverConfirmation(ctx, app, delivery, code, func() time.Time { return later },
		func(_ context.Context, address, sentCode string, expiresAt time.Time) error {
			if address != email || sentCode != code || !expiresAt.Equal(initialExpiry) {
				t.Fatal("retry changed the confirmation")
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, password, func() time.Time { return later }); err != nil {
		t.Fatalf("confirm with the code from the first email: %v", err)
	}
}
