package oauthflow

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

type testRefresh func(context.Context, *oauth2.Token) (*oauth2.Token, error)

func (f testRefresh) RefreshToken(ctx context.Context, t *oauth2.Token) (*oauth2.Token, error) {
	return f(ctx, t)
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAccessChecksGrantForEachRequest(t *testing.T) {
	_, url := dbtest.New(t)
	pool, err := database.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	key := [32]byte{3}
	hash := sha256.Sum256([]byte("oauth-session"))
	var auth connections.Authorization
	if err := pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('access@example.test') RETURNING id)
 INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, hash[:]).Scan(&auth.UserID, &auth.SessionID); err != nil {
		t.Fatal(err)
	}
	save := func(token *oauth2.Token) {
		t.Helper()
		if err := connections.StoreToken(t.Context(), pool, key, auth, "gmail", token); err != nil {
			t.Fatal(err)
		}
	}
	save(&oauth2.Token{AccessToken: "initial", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)})
	count := 0
	base := &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		count++
		expected := "Bearer initial"
		if count == 2 {
			expected = "Bearer renewed"
		}
		if r.Header.Get("Authorization") != expected {
			t.Error("wrong authorization")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, base)
	access := Access{Pool: pool, Key: key, Service: "gmail", Host: "gmail.googleapis.com", Refresher: testRefresh(func(_ context.Context, tok *oauth2.Token) (*oauth2.Token, error) {
		if tok.RefreshToken != "refresh" {
			t.Error("wrong refresh token")
		}
		return &oauth2.Token{AccessToken: "renewed", Expiry: time.Now().Add(time.Hour)}, nil
	})}
	client, err := NewHTTPClient(ctx, access, auth.UserID)
	if err != nil {
		t.Fatal(err)
	}
	call := func() {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://gmail.googleapis.com/test", nil)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	call()
	save(&oauth2.Token{AccessToken: "initial", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Minute)})
	call()
	if count != 2 {
		t.Fatal("wrong request count")
	}
}
