package identity

import (
	"testing"
	"time"
)

func TestSessionValidBeforeExpiry(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	session := Session{ExpiresAt: now.Add(time.Hour)}

	if !session.ValidAt(now) {
		t.Fatal("Expected session to be valid before expiry, but it was not.")
	}
}

func TestSessionInvalidAfterExpiry(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	session := Session{ExpiresAt: now.Add(-time.Hour)}

	if session.ValidAt(now) {
		t.Fatal("expected an expired session to be invalid")
	}
}

func TestSessionInvalidAtExpiry(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	session := Session{ExpiresAt: now}

	if session.ValidAt(now) {
		t.Fatal("expected the session to be invalid at its expiry time")
	}
}

func TestRevokedSessionIsInvalid(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	session := Session{
		ExpiresAt: now.Add(time.Hour),
		RevokedAt: &now,
	}

	if session.ValidAt(now) {
		t.Fatal("expected a revoked session to be invalid")
	}
}
