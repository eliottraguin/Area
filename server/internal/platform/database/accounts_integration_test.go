package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/identity"
)

func TestLocalAccountLifecycle(t *testing.T) {
	_, owner, app := migrated(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	const email, password = "case@example.test", "a test password"

	var code string
	var deliveries int
	send := func(_ context.Context, address, confirmation string) error {
		if address != email || confirmation == "" {
			t.Fatal("expected a confirmation code for the registered address")
		}
		deliveries++
		code = confirmation
		return nil
	}
	if err := identity.RegisterAccount(ctx, app, email, password, now); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := identity.RegisterAccount(ctx, app, "CASE@example.test", "another password", now); err != nil {
		t.Fatalf("duplicate registration: %v", err)
	}
	if ok, err := identity.DeliverConfirmation(ctx, app, now, send); !ok || err != nil {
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
	var code string
	const email, first, second = "expired@example.test", "first password", "second password"
	send := func(_ context.Context, _, confirmation string) error { code = confirmation; return nil }
	register := func(at time.Time, password string) {
		t.Helper()
		if err := identity.RegisterAccount(ctx, app, email, password, at); err != nil {
			t.Fatal(err)
		}
	}
	deliver := func(at time.Time) {
		t.Helper()
		if ok, err := identity.DeliverConfirmation(ctx, app, at, send); !ok || err != nil {
			t.Fatalf("deliver: %t, %v", ok, err)
		}
	}
	register(now, first)
	offline := errors.New("relay unavailable")
	if _, err := identity.DeliverConfirmation(ctx, app, now, func(context.Context, string, string) error { return offline }); !errors.Is(err, offline) {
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
