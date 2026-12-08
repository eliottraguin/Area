package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliottraguin/area/server/internal/identity"
)

func TestFindSession(t *testing.T) {
	_, owner, app := migrated(t)
	ctx := t.Context()
	userID := scalar[string](t, owner,
		`INSERT INTO users (email) VALUES ($1) RETURNING id::text`, "session@example.test")
	expiresAt := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	revokedAt := expiresAt.Add(-time.Hour)

	for _, test := range []struct {
		name      string
		revokedAt *time.Time
	}{
		{name: "active"},
		{name: "revoked", revokedAt: &revokedAt},
	} {
		t.Run(test.name, func(t *testing.T) {
			hash := sha256.Sum256([]byte(test.name))
			mustExec(t, owner, `
				INSERT INTO sessions (user_id, token_hash, expires_at, revoked_at)
				VALUES ($1, $2, $3, $4)
			`, userID, hash[:], expiresAt, test.revokedAt)

			gotUserID, session, err := identity.FindSession(ctx, app, hash[:])
			if err != nil {
				t.Fatalf("FindSession: %v", err)
			}
			if gotUserID != userID || !session.ExpiresAt.Equal(expiresAt) {
				t.Fatalf("got user %q and expiry %v, want %q and %v", gotUserID, session.ExpiresAt, userID, expiresAt)
			}
			if test.revokedAt == nil {
				if session.RevokedAt != nil {
					t.Fatalf("got revocation time %v, want nil", session.RevokedAt)
				}
			} else if session.RevokedAt == nil || !session.RevokedAt.Equal(*test.revokedAt) {
				t.Fatalf("got revocation time %v, want %v", session.RevokedAt, *test.revokedAt)
			}
		})
	}

	t.Run("unknown hash", func(t *testing.T) {
		hash := sha256.Sum256([]byte("unknown"))
		_, _, err := identity.FindSession(ctx, app, hash[:])
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("FindSession: got %v, want pgx.ErrNoRows", err)
		}
	})
}

func TestValidateSession(t *testing.T) {
	_, owner, app := migrated(t)
	userID := scalar[string](t, owner,
		`INSERT INTO users (email) VALUES ($1) RETURNING id::text`, "validation@example.test")
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	for _, session := range []struct {
		token     string
		expiresAt time.Time
		revokedAt *time.Time
	}{
		{token: "valid", expiresAt: now.Add(time.Hour)},
		{token: "expired", expiresAt: now.Add(-time.Hour)},
		{token: "expires now", expiresAt: now},
		{token: "revoked", expiresAt: now.Add(time.Hour), revokedAt: &now},
	} {
		hash := sha256.Sum256([]byte(session.token))
		mustExec(t, owner, `
			INSERT INTO sessions (user_id, token_hash, expires_at, revoked_at)
			VALUES ($1, $2, $3, $4)
		`, userID, hash[:], session.expiresAt, session.revokedAt)
	}

	t.Run("valid token identifies its user", func(t *testing.T) {
		gotUserID, err := identity.ValidateSession(t.Context(), app, "valid", now)
		if err != nil || gotUserID != userID {
			t.Fatalf("got user %q and error %v, want user %q and no error", gotUserID, err, userID)
		}
	})

	for _, test := range []struct {
		name  string
		token string
	}{
		{name: "empty token"},
		{name: "unknown token", token: "unknown"},
		{name: "expired session", token: "expired"},
		{name: "expires exactly now", token: "expires now"},
		{name: "revoked session", token: "revoked"},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotUserID, err := identity.ValidateSession(t.Context(), app, test.token, now)
			if gotUserID != "" || !errors.Is(err, identity.ErrInvalidSession) {
				t.Fatalf("got user %q and error %v, want no user and ErrInvalidSession", gotUserID, err)
			}
		})
	}

	t.Run("canceled database lookup", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		gotUserID, err := identity.ValidateSession(ctx, app, "valid", now)
		if gotUserID != "" || !errors.Is(err, context.Canceled) {
			t.Fatalf("got user %q and error %v, want no user and context.Canceled", gotUserID, err)
		}
	})
}
