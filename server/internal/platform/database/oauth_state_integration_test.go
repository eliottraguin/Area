package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/eliottraguin/area/server/internal/connections"
)

func TestOAuthStateLifecycle(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := context.Background()
	const token = "first session token"
	tokenHash := sha256.Sum256([]byte(token))
	var userID string
	if err := pool.QueryRow(ctx, `
		WITH u AS (INSERT INTO users (email) VALUES ('oauth@example.test') RETURNING id),
		s AS (INSERT INTO sessions (user_id, token_hash, expires_at)
		SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id)
		SELECT user_id::text FROM s`, tokenHash[:]).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	state, err := connections.CreateState(ctx, pool, token, "gmail")
	if err != nil {
		t.Fatal(err)
	}
	otherHash := sha256.Sum256([]byte("another session"))
	if _, err := pool.Exec(ctx, `
		WITH u AS (INSERT INTO users (email) VALUES ('other-oauth@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at)
		SELECT id, $1, now() + interval '1 hour' FROM u`, otherHash[:]); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct{ state, token, service string }{
		{"invalid", token, "gmail"},
		{state, "another session", "gmail"},
		{state, token, "github"},
	} {
		if _, err := connections.ConsumeState(ctx, pool, input.state, input.token, input.service); !errors.Is(err, connections.ErrInvalidState) {
			t.Fatalf("unexpected result for invalid state: %v", err)
		}
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := connections.ConsumeState(ctx, pool, state, token, "gmail")
			if err == nil && got == userID {
				successes.Add(1)
			} else if !errors.Is(err, connections.ErrInvalidState) {
				t.Errorf("consume: user = %q, err = %v", got, err)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("successful consumptions = %d, want 1", successes.Load())
	}
	expired, err := connections.CreateState(ctx, pool, token, "gmail")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oauth_states SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.ConsumeState(ctx, pool, expired, token, "gmail"); !errors.Is(err, connections.ErrInvalidState) {
		t.Fatalf("expired state: %v", err)
	}
	pending, err := connections.CreateState(ctx, pool, token, "gmail")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE token_hash = $1`, tokenHash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.ConsumeState(ctx, pool, pending, token, "gmail"); !errors.Is(err, connections.ErrInvalidState) {
		t.Fatalf("state for revoked session: %v", err)
	}
	if _, err := connections.CreateState(ctx, pool, token, "gmail"); !errors.Is(err, connections.ErrInvalidState) {
		t.Fatalf("revoked session: %v", err)
	}
}
