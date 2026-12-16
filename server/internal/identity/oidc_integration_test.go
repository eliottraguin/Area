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

type testProvider string

func (p testProvider) Issuer() string { return string(p) }
func (p testProvider) AuthorizationURL(state, _, _ string) string {
	return p.Issuer() + "/?state=" + state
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
	service, err := NewOIDC(pool, [32]byte{}, "https://area.example/auth", "area://oauth/callback",
		OIDCRegistration{ID: "google", Provider: testProvider("https://accounts.google.com"), Callback: "https://area.example/oidc/google/callback"})
	o := service.Provider("google")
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

func TestOIDCProviderIsolation(t *testing.T) {
	_, runtime := dbtest.New(t)
	ctx := t.Context()
	pool, err := database.Open(ctx, runtime)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	first := OIDCRegistration{"first", testProvider("https://first.example"), "https://area.example/oidc/first/callback"}
	second := OIDCRegistration{"second", testProvider("https://second.example"), "https://area.example/oidc/second/callback"}
	service := func(registrations ...OIDCRegistration) *OIDC {
		o, err := NewOIDC(pool, [32]byte{}, "https://area.example/auth", "area://oauth/callback", registrations...)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	both := service(first, second)
	a, b := both.Provider(first.ID), both.Provider(second.ID)
	verifier := oauth2.GenerateVerifier()
	location, err := b.Start(ctx, "web", oauth2.S256ChallengeFromVerifier(verifier), "")
	if err != nil {
		t.Fatal(err)
	}
	start, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	handle := start.Query().Get("request")
	if _, err := a.Authorize(ctx, handle); !errors.Is(err, ErrOIDCCallback) {
		t.Fatalf("cross-provider request: %v", err)
	}
	auth, err := b.Authorize(ctx, handle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Callback(ctx, auth.State, auth.Cookie, "code"); !errors.Is(err, ErrOIDCCallback) {
		t.Fatalf("cross-provider state: %v", err)
	}
	finish, err := b.Callback(ctx, auth.State, auth.Cookie, "code")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(finish)
	if err != nil {
		t.Fatal(err)
	}
	code := u.Query().Get("code")
	second.Callback = "https://other.example/oidc/second/callback"
	for _, stale := range []*OIDC{service(first), service(second)} {
		if _, err := stale.Exchange(ctx, code, verifier); !errors.Is(err, ErrOIDCProof) {
			t.Fatalf("stale registration: %v", err)
		}
	}
	result, err := both.Exchange(ctx, code, verifier)
	if err != nil || result.Status != "account_choice_required" {
		t.Fatalf("valid exchange: %v", err)
	}
	if _, err := service(first).Register(ctx, result.Proof, verifier); !errors.Is(err, ErrOIDCProof) {
		t.Fatalf("disabled provider proof: %v", err)
	}
	if _, err := both.Register(ctx, result.Proof, verifier); err != nil {
		t.Fatal(err)
	}
}
