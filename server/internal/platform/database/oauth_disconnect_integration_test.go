package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

type revokeFunc func(context.Context, *oauth2.Token) error
type exchangeFunc func(context.Context, string, string) (*oauth2.Token, error)

func (f exchangeFunc) ExchangeCode(ctx context.Context, state, code string) (*oauth2.Token, error) {
	return f(ctx, state, code)
}

func (f revokeFunc) RevokeToken(ctx context.Context, token *oauth2.Token) error {
	return f(ctx, token)
}

func TestOAuthDisconnect(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{8}
	sessionToken := "disconnect-session"
	hash := sha256.Sum256([]byte(sessionToken))
	var userID, sessionID string
	if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('disconnect@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $1, now() + interval '1 hour' FROM u
		RETURNING user_id::text, id::text`, hash[:]).Scan(&userID, &sessionID); err != nil {
		t.Fatal(err)
	}
	grant := &oauth2.Token{AccessToken: "access", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}
	if err := connections.StoreToken(ctx, pool, key, connections.Authorization{UserID: userID, SessionID: sessionID}, "gmail", grant); err != nil {
		t.Fatal(err)
	}
	state, proof, err := connections.CreateWebState(ctx, pool, sessionToken, "gmail", "http://localhost/services")
	if err != nil {
		t.Fatal(err)
	}
	authorization, err := connections.ConsumeWebAuthorization(ctx, pool, state, proof, "gmail")
	if err != nil {
		t.Fatal(err)
	}
	failed := revokeFunc(func(context.Context, *oauth2.Token) error { return errors.New("sensitive response") })
	if err := connections.Disconnect(ctx, pool, &key, userID, "gmail", failed); !errors.Is(err, connections.ErrRevocationFailed) {
		t.Fatalf("failed revocation: %v", err)
	}
	services, err := connections.ListServices(ctx, pool, userID)
	if err != nil || len(services) != 1 {
		t.Fatalf("failed revocation removed connection: %v", err)
	}
	called := false
	revoke := revokeFunc(func(_ context.Context, token *oauth2.Token) error {
		called = token.RefreshToken == "refresh"
		return nil
	})
	if err := connections.Disconnect(ctx, pool, &key, userID, "gmail", revoke); err != nil || !called {
		t.Fatalf("disconnect failed: %v", err)
	}
	if err := connections.StoreToken(ctx, pool, key, authorization, "gmail", grant); !errors.Is(err, connections.ErrInvalidState) {
		t.Fatalf("callback revived disconnected service: %v", err)
	}
	if err := connections.Disconnect(ctx, pool, &key, userID, "gmail", revoke); err != nil {
		t.Fatalf("disconnect is not idempotent: %v", err)
	}
	services, err = connections.ListServices(ctx, pool, userID)
	if err != nil || len(services) != 0 {
		t.Fatalf("service still connected: %v", err)
	}
}

func TestDisconnectWaitsForInFlightCodeExchange(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{9}
	sessionToken := "callback-race-session"
	hash := sha256.Sum256([]byte(sessionToken))
	var userID string
	if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('callback-race@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id::text`, hash[:]).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	state, proof, err := connections.CreateWebState(ctx, pool, sessionToken, "gmail", "http://localhost/services")
	if err != nil {
		t.Fatal(err)
	}
	started, release, completed := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	exchanger := exchangeFunc(func(ctx context.Context, _, _ string) (*oauth2.Token, error) {
		close(started)
		select {
		case <-release:
			return &oauth2.Token{AccessToken: "new-access", RefreshToken: "new-refresh", Expiry: time.Now().Add(time.Hour)}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	go func() {
		code := "code"
		_, _, err := connections.CompleteWebConsent(ctx, pool, key, exchanger, state, proof, "gmail", &code)
		completed <- err
	}()
	select {
	case <-started:
	case err := <-completed:
		t.Fatalf("callback finished before exchange started: %v", err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for exchange to start")
	}
	finished := make(chan error, 1)
	revoked := make(chan string, 1)
	go func() {
		finished <- connections.Disconnect(ctx, pool, &key, userID, "gmail", revokeFunc(func(_ context.Context, token *oauth2.Token) error {
			revoked <- token.RefreshToken
			return nil
		}))
	}()
	select {
	case err := <-finished:
		t.Fatalf("disconnect finished before exchange: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-completed; err != nil {
		t.Fatalf("callback failed: %v", err)
	}
	if err := <-finished; err != nil {
		t.Fatalf("disconnect failed: %v", err)
	}
	select {
	case token := <-revoked:
		if token != "new-refresh" {
			t.Fatal("disconnect did not revoke the newly exchanged grant")
		}
	default:
		t.Fatal("disconnect did not revoke the new grant")
	}
	services, err := connections.ListServices(ctx, pool, userID)
	if err != nil || len(services) != 0 {
		t.Fatalf("connection remained after disconnect: %v", err)
	}
}

func TestOAuthExchangeTimeoutConsumesState(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{8}
	sessionToken := "timeout-exchange-session"
	hash := sha256.Sum256([]byte(sessionToken))
	if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('exchange-timeout@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $1, now() + interval '1 hour' FROM u`, hash[:]); err != nil {
		t.Fatal(err)
	}
	state, proof, err := connections.CreateWebState(ctx, pool, sessionToken, "gmail", "http://localhost/services")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	exchanger := exchangeFunc(func(ctx context.Context, _, _ string) (*oauth2.Token, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	})
	code := "authorization-code"
	if _, _, err := connections.CompleteWebConsent(ctx, pool, key, exchanger, state, proof, "gmail", &code); !errors.Is(err, connections.ErrCodeExchange) {
		t.Fatalf("timed-out exchange: %v", err)
	}
	stateHash := sha256.Sum256([]byte(state))
	var consumed bool
	if err := pool.QueryRow(ctx, `SELECT consumed_at IS NOT NULL FROM oauth_states WHERE state_hash = $1`, stateHash[:]).Scan(&consumed); err != nil || !consumed {
		t.Fatalf("timed-out exchange did not consume state: consumed=%t, err=%v", consumed, err)
	}
	if _, _, err := connections.CompleteWebConsent(ctx, pool, key, exchanger, state, proof, "gmail", &code); !errors.Is(err, connections.ErrInvalidState) {
		t.Fatalf("replayed callback: %v", err)
	}
	if calls != 1 {
		t.Fatalf("provider exchange calls = %d, want 1", calls)
	}
}

func TestOAuthOperationsFinishAfterClientCancellation(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{4}
	sessionToken := "cancelled-client-session"
	hash := sha256.Sum256([]byte(sessionToken))
	var userID string
	if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('cancelled-client@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id::text`, hash[:]).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	state, proof, err := connections.CreateWebState(ctx, pool, sessionToken, "gmail", "http://localhost/services")
	if err != nil {
		t.Fatal(err)
	}
	requestCtx, cancel := context.WithCancel(ctx)
	exchanger := exchangeFunc(func(context.Context, string, string) (*oauth2.Token, error) {
		cancel()
		return &oauth2.Token{AccessToken: "access", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}, nil
	})
	code := "code"
	if _, result, err := connections.CompleteWebConsent(requestCtx, pool, key, exchanger, state, proof, "gmail", &code); err != nil || result != "connected" {
		t.Fatalf("cancelled callback = %s, %v", result, err)
	}
	requestCtx, cancel = context.WithCancel(ctx)
	revoker := revokeFunc(func(context.Context, *oauth2.Token) error { cancel(); return nil })
	if err := connections.Disconnect(requestCtx, pool, &key, userID, "gmail", revoker); err != nil {
		t.Fatalf("cancelled disconnect: %v", err)
	}
	services, err := connections.ListServices(ctx, pool, userID)
	if err != nil || len(services) != 0 {
		t.Fatalf("connection remained after disconnect: %v", err)
	}
}
