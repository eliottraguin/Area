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
	if err := identity.RegisterAccount(ctx, app, email, password, now, send); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := identity.RegisterAccount(ctx, app, "CASE@example.test", "another password", now, send); err != nil {
		t.Fatalf("duplicate registration: %v", err)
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
	if err := identity.ConfirmAccount(ctx, app, "unknown@example.test", "000000", now); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("unknown confirmation: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, now); err != nil {
		t.Fatalf("confirm account: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, email, code, now); !errors.Is(err, identity.ErrInvalidConfirmation) {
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
	err := identity.RegisterAccount(ctx, app, "expired@example.test", "test password", now, func(_ context.Context, _, confirmation string) error {
		code = confirmation
		return nil
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := identity.ConfirmAccount(ctx, app, "expired@example.test", code, now.Add(30*time.Minute)); !errors.Is(err, identity.ErrInvalidConfirmation) {
		t.Fatalf("expired confirmation: %v", err)
	}
}
