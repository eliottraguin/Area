package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

type refreshFunc func(context.Context, *oauth2.Token) (*oauth2.Token, error)

func (f refreshFunc) RefreshToken(ctx context.Context, token *oauth2.Token) (*oauth2.Token, error) {
	return f(ctx, token)
}

func TestOAuthTokenRefresh(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := context.Background()
	key := [32]byte{7}
	hash := sha256.Sum256([]byte("session"))
	var userID, sessionID string
	if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('token@example.test') RETURNING id)
		INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $1, now() + interval '1 hour' FROM u
		RETURNING user_id::text, id::text`, hash[:]).Scan(&userID, &sessionID); err != nil {
		t.Fatal(err)
	}
	auth := connections.Authorization{UserID: userID, SessionID: sessionID}
	store := func(token *oauth2.Token) {
		t.Helper()
		if err := connections.StoreToken(ctx, pool, key, auth, "gmail", token); err != nil {
			t.Fatal(err)
		}
	}
	store(&oauth2.Token{AccessToken: "old-access", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)})
	var calls atomic.Int32
	refresh := refreshFunc(func(_ context.Context, token *oauth2.Token) (*oauth2.Token, error) {
		calls.Add(1)
		if token.RefreshToken != "old-refresh" {
			t.Errorf("unexpected refresh token")
		}
		return &oauth2.Token{AccessToken: "new-access", RefreshToken: "new-refresh", Expiry: time.Now().Add(time.Hour)}, nil
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, err := connections.AccessToken(ctx, pool, key, userID, "gmail", refresh)
			if err != nil || token.AccessToken != "new-access" || token.RefreshToken != "new-refresh" {
				t.Errorf("access token: %v", err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", calls.Load())
	}
	var ciphertext []byte
	if err := pool.QueryRow(ctx, `SELECT token_ciphertext FROM connections WHERE user_id = $1 AND service = 'gmail'`, userID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ciphertext), "new-access") || strings.Contains(string(ciphertext), "new-refresh") {
		t.Fatal("renewed grant stored in clear text")
	}
	if _, err := connections.AccessToken(ctx, pool, key, userID, "other", refresh); !errors.Is(err, connections.ErrConnectionNotFound) {
		t.Fatalf("missing connection: %v", err)
	}
	store(&oauth2.Token{AccessToken: "expired", RefreshToken: "retained", Expiry: time.Now().Add(-time.Hour)})
	failed := refreshFunc(func(context.Context, *oauth2.Token) (*oauth2.Token, error) { return nil, errors.New("secret response") })
	if _, err := connections.AccessToken(ctx, pool, key, userID, "gmail", failed); !errors.Is(err, connections.ErrTokenRefresh) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("refresh failure: %v", err)
	}
	statuses, err := connections.ListServices(ctx, pool, userID)
	if err != nil || len(statuses) != 1 || statuses[0].ReconnectRequired {
		t.Fatalf("transient error changed connection status: %v", err)
	}
	for _, failure := range []error{
		&oauth2.RetrieveError{ErrorCode: "invalid_grant"},
		connections.ErrReconnectRequired,
	} {
		store(&oauth2.Token{AccessToken: "expired", RefreshToken: "retained", Expiry: time.Now().Add(-time.Hour)})
		invalid := refreshFunc(func(context.Context, *oauth2.Token) (*oauth2.Token, error) {
			return nil, failure
		})
		if _, err := connections.AccessToken(ctx, pool, key, userID, "gmail", invalid); !errors.Is(err, connections.ErrReconnectRequired) {
			t.Fatalf("invalid grant: %v", err)
		}
		statuses, err = connections.ListServices(ctx, pool, userID)
		if err != nil || len(statuses) != 1 || !statuses[0].ReconnectRequired || statuses[0].ReconnectReason == nil || *statuses[0].ReconnectReason != "grant_invalid" {
			t.Fatalf("invalid grant did not require reconnection: %v", err)
		}
		if _, err := connections.AccessToken(ctx, pool, key, userID, "gmail", refresh); !errors.Is(err, connections.ErrReconnectRequired) {
			t.Fatalf("invalid grant was reused: %v", err)
		}
	}
	store(&oauth2.Token{AccessToken: "expired", RefreshToken: "retained", Expiry: time.Now().Add(-time.Hour)})
	statuses, err = connections.ListServices(ctx, pool, userID)
	if err != nil || len(statuses) != 1 || statuses[0].ReconnectRequired || statuses[0].ReconnectReason != nil {
		t.Fatalf("reconnection did not clear invalid status: %v", err)
	}
	store(&oauth2.Token{AccessToken: "expired-without-refresh", Expiry: time.Now().Add(-time.Hour)})
	if _, err := connections.AccessToken(ctx, pool, key, userID, "gmail", refresh); !errors.Is(err, connections.ErrReconnectRequired) {
		t.Fatalf("expired grant without refresh token: %v", err)
	}
	statuses, err = connections.ListServices(ctx, pool, userID)
	if err != nil || len(statuses) != 1 || !statuses[0].ReconnectRequired || statuses[0].ReconnectReason == nil || *statuses[0].ReconnectReason != "grant_expired" {
		t.Fatalf("missing expired grant reason: %v", err)
	}
	store(&oauth2.Token{AccessToken: "expired", RefreshToken: "retained", Expiry: time.Now().Add(-time.Hour)})
	retain := refreshFunc(func(context.Context, *oauth2.Token) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "renewed", Expiry: time.Now().Add(time.Hour)}, nil
	})
	got, err := connections.AccessToken(ctx, pool, key, userID, "gmail", retain)
	if err != nil || got.RefreshToken != "retained" {
		t.Fatalf("refresh token not retained: %v", err)
	}
	store(&oauth2.Token{AccessToken: "expired-again", RefreshToken: "old", Expiry: time.Now().Add(-time.Hour)})
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	blocked := refreshFunc(func(ctx context.Context, _ *oauth2.Token) (*oauth2.Token, error) {
		close(started)
		select {
		case <-release:
			return &oauth2.Token{AccessToken: "refreshed", RefreshToken: "rotated", Expiry: time.Now().Add(time.Hour)}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	go func() {
		_, err := connections.AccessToken(ctx, pool, key, userID, "gmail", blocked)
		finished <- err
	}()
	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("token refresh finished before it started: %v", err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for token refresh to start")
	}
	reconnected := make(chan error, 1)
	go func() {
		reconnected <- connections.StoreToken(ctx, pool, key, auth, "gmail", &oauth2.Token{AccessToken: "reconnected", RefreshToken: "new-grant", Expiry: time.Now().Add(time.Hour)})
	}()
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if err := <-reconnected; err != nil {
		t.Fatal(err)
	}
	got, err = connections.AccessToken(ctx, pool, key, userID, "gmail", refresh)
	if err != nil || got.AccessToken != "reconnected" || got.RefreshToken != "new-grant" {
		t.Fatalf("reconnection was overwritten: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET disabled_at = now() WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.AccessToken(ctx, pool, key, userID, "gmail", refresh); !errors.Is(err, connections.ErrConnectionNotFound) {
		t.Fatalf("disabled account: %v", err)
	}
}

func TestRefreshRejectedPreservesNewGrant(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{4}
	hash := sha256.Sum256([]byte("rejected-test"))
	var auth connections.Authorization
	if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ('rejected@example.test') RETURNING id)
 INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, hash[:]).Scan(&auth.UserID, &auth.SessionID); err != nil {
		t.Fatal(err)
	}
	put := func(access string) {
		t.Helper()
		if err := connections.StoreToken(ctx, pool, key, auth, "gmail", &oauth2.Token{AccessToken: access, RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	put("old")
	calls := 0
	refresh := refreshFunc(func(_ context.Context, tok *oauth2.Token) (*oauth2.Token, error) {
		calls++
		if tok.Valid() {
			t.Error("rejected token was not forced expired")
		}
		return &oauth2.Token{AccessToken: "renewed", Expiry: time.Now().Add(time.Hour)}, nil
	})
	result, err := connections.RefreshRejected(ctx, pool, key, auth.UserID, "gmail", "old", refresh)
	if err != nil || result.AccessToken != "renewed" || result.RefreshToken != "refresh" || calls != 1 {
		t.Fatalf("refresh: %v", err)
	}
	put("reconnected")
	result, err = connections.RefreshRejected(ctx, pool, key, auth.UserID, "gmail", "old", refresh)
	if err != nil || result.AccessToken != "reconnected" || calls != 1 {
		t.Fatalf("late rejection: %v", err)
	}
}
