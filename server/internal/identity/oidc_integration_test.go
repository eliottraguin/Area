package identity

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

type testProvider struct{}

func (testProvider) Issuer() string { return "https://accounts.google.com" }
func (testProvider) AuthorizationURL(state, _, _ string) string {
	return "https://accounts.google.com/?state=" + state
}
func (p testProvider) Exchange(_ context.Context, _, _ string, _ []byte) (VerifiedIdentity, error) {
	return VerifiedIdentity{Issuer: p.Issuer(), Subject: "one", Email: "new@example.test", EmailVerified: true}, nil
}

// Exercise the same roles as Compose, including the locks needed for link.
func TestConcurrentLinksWithRuntimeRole(t *testing.T) {
	_, runtime := dbtest.New(t)
	ctx := t.Context()
	pool, err := database.Open(ctx, runtime)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	o, err := NewOIDC(pool, testProvider{}, [32]byte{}, "https://area.example/oidc/google/callback", "https://area.example/auth", "area://oauth/callback")
	if err != nil {
		t.Fatal(err)
	}
	type attempt struct{ token, verifier, proof string }
	var attempts []attempt
	for _, token := range []string{"first", "second"} {
		_, err = pool.Exec(ctx, `WITH account AS (
 INSERT INTO users (email, confirmed_at) VALUES ($1,now()) RETURNING id)
 INSERT INTO sessions (user_id, token_hash, expires_at)
 SELECT id, $2, now()+interval '1 hour' FROM account`, token+"@example.test", digest(token))
		if err != nil {
			t.Fatal(err)
		}
		verifier := oauth2.GenerateVerifier()
		location, err := o.Start(ctx, "web", oauth2.S256ChallengeFromVerifier(verifier), token)
		if err != nil {
			t.Fatal(err)
		}
		start, err := url.Parse(location)
		if err != nil {
			t.Fatal(err)
		}
		handle := start.Query().Get("request")
		auth, err := o.Authorize(ctx, handle)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := o.Authorize(ctx, handle); !errors.Is(err, ErrOIDCCallback) {
			t.Fatal("request replay")
		}
		finish, err := o.Callback(ctx, auth.State, auth.Cookie, "code")
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(finish)
		if err != nil {
			t.Fatal(err)
		}
		result, err := o.Exchange(ctx, u.Query().Get("code"), verifier)
		if err != nil || result.Status != "account_link_required" {
			t.Fatalf("exchange: %v", err)
		}
		attempts = append(attempts, attempt{token, verifier, result.Proof})
	}
	results := make(chan error, len(attempts))
	for _, a := range attempts {
		go func() { results <- o.Link(ctx, a.token, a.proof, a.verifier) }()
	}
	success, conflict := 0, 0
	for range attempts {
		switch err := <-results; {
		case err == nil:
			success++
		case errors.Is(err, ErrIdentityLinked):
			conflict++
		default:
			t.Error(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal("only one account can link the identity")
	}
	if err := o.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
}
