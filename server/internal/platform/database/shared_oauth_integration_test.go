package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

func TestSharedOAuthGrant(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	key := [32]byte{9}
	var accounts []connections.Authorization
	for i := range 4 {
		hash := sha256.Sum256([]byte(fmt.Sprintf("shared-session-%d", i)))
		var auth connections.Authorization
		err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email) VALUES ($1) RETURNING id)
			INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$2,now()+interval '1 hour' FROM u
			RETURNING user_id::text,id::text`, fmt.Sprintf("shared%d@example.test", i), hash[:]).Scan(&auth.UserID, &auth.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		accounts = append(accounts, auth)
	}
	identity := connections.SharedIdentity{Tenant: "T1", Subject: "U1"}
	put := func(auth connections.Authorization, identity connections.SharedIdentity, access string, expiry time.Time) {
		t.Helper()
		token := connections.WithSharedIdentity(&oauth2.Token{AccessToken: access, RefreshToken: "refresh-secret", Expiry: expiry}, identity)
		if err := connections.StoreToken(ctx, pool, key, auth, "slack", token); err != nil {
			t.Fatal(err)
		}
	}
	put(accounts[0], identity, "old", time.Now().Add(-time.Hour))
	put(accounts[1], identity, "old", time.Now().Add(-time.Hour))
	put(accounts[2], connections.SharedIdentity{Tenant: "T1", Subject: "U2"}, "other", time.Now().Add(time.Hour))
	put(accounts[3], connections.SharedIdentity{Tenant: "T2", Subject: "U1"}, "other-workspace", time.Now().Add(time.Hour))
	var grants int
	var ciphertext []byte
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM shared_oauth_grants`).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT token_ciphertext FROM shared_oauth_grants WHERE tenant_id='T1' AND subject_id='U1'`).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if grants != 3 || strings.Contains(string(ciphertext), "refresh-secret") {
		t.Fatal("shared grants were duplicated or stored in clear")
	}
	var calls atomic.Int32
	refresh := refreshFunc(func(_ context.Context, token *oauth2.Token) (*oauth2.Token, error) {
		calls.Add(1)
		if token.RefreshToken != "refresh-secret" {
			t.Error("wrong refresh token")
		}
		return &oauth2.Token{AccessToken: "renewed", RefreshToken: "rotated", Expiry: time.Now().Add(time.Hour)}, nil
	})
	var wg sync.WaitGroup
	for i := range 12 {
		auth := accounts[i%2]
		wg.Go(func() {
			token, err := connections.AccessToken(ctx, pool, key, auth.UserID, "slack", refresh)
			if err != nil || token.AccessToken != "renewed" || token.RefreshToken != "rotated" {
				t.Errorf("shared refresh: %v", err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("shared refresh ran %d times", calls.Load())
	}
	other, err := connections.AccessToken(ctx, pool, key, accounts[2].UserID, "slack", refresh)
	if err != nil || other.AccessToken != "other" {
		t.Fatalf("other identity was changed: %v", err)
	}
	other, err = connections.AccessToken(ctx, pool, key, accounts[3].UserID, "slack", refresh)
	if err != nil || other.AccessToken != "other-workspace" {
		t.Fatalf("other workspace was changed: %v", err)
	}
	put(accounts[0], identity, "expired", time.Now().Add(-time.Hour))
	invalid := refreshFunc(func(context.Context, *oauth2.Token) (*oauth2.Token, error) {
		return nil, connections.ErrReconnectRequired
	})
	if _, err := connections.AccessToken(ctx, pool, key, accounts[1].UserID, "slack", invalid); !errors.Is(err, connections.ErrReconnectRequired) {
		t.Fatalf("invalid shared refresh: %v", err)
	}
	statuses, err := connections.ListServices(ctx, pool, accounts[0].UserID)
	if err != nil || len(statuses) != 1 || !statuses[0].ReconnectRequired || statuses[0].ReconnectReason == nil || *statuses[0].ReconnectReason != "grant_invalid" {
		t.Fatalf("invalid shared refresh did not propagate: %v", err)
	}
	put(accounts[0], identity, "renewed", time.Now().Add(time.Hour))
	if err := connections.RejectToken(ctx, pool, key, accounts[0].UserID, "slack", "renewed"); err != nil {
		t.Fatal(err)
	}
	for _, auth := range accounts[:2] {
		statuses, err := connections.ListServices(ctx, pool, auth.UserID)
		if err != nil || len(statuses) != 1 || !statuses[0].ReconnectRequired {
			t.Fatalf("shared rejection did not propagate: %v", err)
		}
	}
	put(accounts[0], identity, "reconnected", time.Now().Add(time.Hour))
	token, err := connections.AccessToken(ctx, pool, key, accounts[1].UserID, "slack", refresh)
	if err != nil || token.AccessToken != "reconnected" {
		t.Fatalf("shared reconnection did not propagate: %v", err)
	}
	var revocations atomic.Int32
	revoke := revokeFunc(func(_ context.Context, token *oauth2.Token) error {
		revocations.Add(1)
		if token.AccessToken != "reconnected" || token.RefreshToken != "refresh-secret" {
			t.Error("wrong shared token sent for revocation")
		}
		return nil
	})
	if err := connections.Disconnect(ctx, pool, &key, accounts[0].UserID, "slack", revoke); err != nil || revocations.Load() != 0 {
		t.Fatalf("first disconnect: revocations=%d, err=%v", revocations.Load(), err)
	}
	if _, err := connections.AccessToken(ctx, pool, key, accounts[0].UserID, "slack", refresh); !errors.Is(err, connections.ErrConnectionNotFound) {
		t.Fatalf("disconnected account retained access: %v", err)
	}
	if _, err := connections.AccessToken(ctx, pool, key, accounts[1].UserID, "slack", refresh); err != nil {
		t.Fatalf("disconnect broke shared grant: %v", err)
	}
	if err := connections.RejectToken(ctx, pool, key, accounts[1].UserID, "slack", "reconnected"); err != nil {
		t.Fatal(err)
	}
	statuses, err = connections.ListServices(ctx, pool, accounts[1].UserID)
	if err != nil || len(statuses) != 1 || !statuses[0].ReconnectRequired {
		t.Fatalf("rejected grant did not require reconnect: %v", err)
	}
	failed := revokeFunc(func(context.Context, *oauth2.Token) error { return errors.New("provider unavailable") })
	if err := connections.Disconnect(ctx, pool, &key, accounts[1].UserID, "slack", failed); !errors.Is(err, connections.ErrRevocationFailed) {
		t.Fatalf("failed shared revocation: %v", err)
	}
	if err := connections.Disconnect(ctx, pool, &key, accounts[1].UserID, "slack", revoke); err != nil || revocations.Load() != 1 {
		t.Fatalf("retry last disconnect: revocations=%d, err=%v", revocations.Load(), err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM shared_oauth_grants`).Scan(&grants); err != nil || grants != 2 {
		t.Fatalf("unused shared grant retained: %d %v", grants, err)
	}
	for _, auth := range accounts[:2] {
		put(auth, identity, "reconnected", time.Now().Add(time.Hour))
	}
	revocations.Store(0)
	for _, auth := range accounts[:2] {
		wg.Go(func() {
			if err := connections.Disconnect(ctx, pool, &key, auth.UserID, "slack", revoke); err != nil {
				t.Errorf("concurrent disconnect: %v", err)
			}
		})
	}
	wg.Wait()
	if revocations.Load() != 1 {
		t.Fatalf("concurrent disconnects ran %d revocations, want one", revocations.Load())
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, accounts[2].UserID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM shared_oauth_grants`).Scan(&grants); err != nil || grants != 1 {
		t.Fatalf("account deletion retained the grant: %d %v", grants, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, accounts[3].UserID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM shared_oauth_grants`).Scan(&grants); err != nil || grants != 0 {
		t.Fatalf("last account deletion retained the grant: %d %v", grants, err)
	}
}

func TestConcurrentSharedGrantReplacementCleansUp(t *testing.T) {
	_, _, pool := migrated(t)
	ctx := t.Context()
	var first, second, oldGrant, firstGrant, secondGrant string
	for i, target := range []*string{&first, &second} {
		if err := pool.QueryRow(ctx, `INSERT INTO users(email) VALUES ($1) RETURNING id::text`, fmt.Sprintf("replace%d@example.test", i)).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	for i, target := range []*string{&oldGrant, &firstGrant, &secondGrant} {
		if err := pool.QueryRow(ctx, `INSERT INTO shared_oauth_grants(service,tenant_id,subject_id,token_ciphertext)
			VALUES ('slack','workspace',$1,'encrypted') RETURNING id::text`, fmt.Sprintf("user%d", i)).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO connections(user_id,service,shared_grant_id) VALUES ($1,'slack',$3),($2,'slack',$3)`, first, second, oldGrant); err != nil {
		t.Fatal(err)
	}
	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx1.Rollback(context.Background()) }()
	if _, err := tx1.Exec(ctx, `UPDATE connections SET shared_grant_id=$2 WHERE user_id=$1 AND service='slack'`, first, firstGrant); err != nil {
		t.Fatal(err)
	}
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback(context.Background()) }()
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		close(started)
		_, err := tx2.Exec(ctx, `UPDATE connections SET shared_grant_id=$2 WHERE user_id=$1 AND service='slack'`, second, secondGrant)
		finished <- err
	}()
	<-started
	select {
	case err := <-finished:
		t.Fatalf("second replacement did not wait for cleanup lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var remains bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shared_oauth_grants WHERE id=$1)`, oldGrant).Scan(&remains); err != nil || remains {
		t.Fatalf("old shared grant retained: %v", err)
	}
}
