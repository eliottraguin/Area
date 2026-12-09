package database_test

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

func TestOAuthTwoUsersSameService(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{6}
	type account struct {
		userID, sessionID, access, refresh string
	}
	accounts := []account{
		{access: "first-access", refresh: "first-refresh"},
		{access: "second-access", refresh: "second-refresh"},
	}
	for i := range accounts {
		account := &accounts[i]
		email := []string{"first-oauth@example.test", "second-oauth@example.test"}[i]
		hash := sha256.Sum256([]byte(email))
		if err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users (email) VALUES ($1) RETURNING id)
			INSERT INTO sessions (user_id, token_hash, expires_at) SELECT id, $2, now() + interval '1 hour' FROM u
			RETURNING user_id::text, id::text`, email, hash[:]).Scan(&account.userID, &account.sessionID); err != nil {
			t.Fatal(err)
		}
		expiry := time.Now().Add(time.Hour)
		if i == 0 {
			expiry = time.Now().Add(-time.Hour)
		}
		if err := connections.StoreToken(ctx, pool, key, connections.Authorization{UserID: account.userID, SessionID: account.sessionID}, "gmail", &oauth2.Token{AccessToken: account.access, RefreshToken: account.refresh, Expiry: expiry}); err != nil {
			t.Fatal(err)
		}
	}
	refresh := refreshFunc(func(_ context.Context, token *oauth2.Token) (*oauth2.Token, error) {
		if token.RefreshToken != accounts[0].refresh {
			t.Fatal("refresh used another user's grant")
		}
		return &oauth2.Token{AccessToken: "first-renewed", RefreshToken: "first-rotated", Expiry: time.Now().Add(time.Hour)}, nil
	})
	first, err := connections.AccessToken(ctx, pool, key, accounts[0].userID, "gmail", refresh)
	if err != nil || first.AccessToken != "first-renewed" {
		t.Fatalf("first user refresh failed: %v", err)
	}
	second, err := connections.AccessToken(ctx, pool, key, accounts[1].userID, "gmail", refresh)
	if err != nil || second.AccessToken != accounts[1].access || second.RefreshToken != accounts[1].refresh {
		t.Fatalf("second user's grant changed: %v", err)
	}
	var revokedTokens []string
	revoke := revokeFunc(func(_ context.Context, token *oauth2.Token) error {
		revokedTokens = append(revokedTokens, token.RefreshToken)
		return nil
	})
	if err := connections.Disconnect(ctx, pool, &key, accounts[0].userID, "gmail", revoke); err != nil {
		t.Fatal(err)
	}
	if len(revokedTokens) != 1 || revokedTokens[0] != "first-rotated" {
		t.Fatal("disconnect did not revoke exactly the first user's refreshed grant")
	}
	second, err = connections.AccessToken(ctx, pool, key, accounts[1].userID, "gmail", refresh)
	if err != nil || second.AccessToken != accounts[1].access {
		t.Fatalf("first user's disconnect affected second stored grant: %v", err)
	}
}
