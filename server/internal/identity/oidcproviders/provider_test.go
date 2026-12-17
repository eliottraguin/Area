package oidcproviders

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/eliottraguin/area/server/internal/identity"
)

// Only the transport changes. The test exercises the production verifier,
// Google URLs, algorithm allowlist and JWKS cache.
type localGoogle struct{ server *httptest.Server }

func (g localGoogle) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	switch req.URL.String() {
	case "https://oauth2.googleapis.com/token":
		local.URL.Path = "/token"
	case "https://www.googleapis.com/oauth2/v3/certs":
		local.URL.Path = "/keys"
	default:
		return nil, errors.New("unexpected outbound request")
	}
	local.URL.Scheme = "http"
	local.URL.Host = g.server.Listener.Addr().String()
	return g.server.Client().Transport.RoundTrip(local)
}

func TestGoogleVerification(t *testing.T) {
	const callback = "https://area.example/api/oidc/google/callback"
	const issuer = "https://accounts.google.com"
	env := map[string]string{"AREA_OIDC_GOOGLE_CLIENT_ID": "client", "AREA_OIDC_GOOGLE_CLIENT_SECRET": "test-secret", "AREA_OIDC_GOOGLE_REDIRECT_URL": callback}
	providers, err := Load(func(k string) string { return env[k] }, true)
	if err != nil || len(providers) != 1 {
		t.Fatalf("load: %v", err)
	}
	p := providers[0].Provider.(*provider)
	u, err := url.Parse(p.AuthorizationURL("state", "nonce", "challenge"))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"scope": "openid email", "state": "state", "nonce": "nonce", "redirect_uri": callback,
		"code_challenge": "challenge", "code_challenge_method": "S256", "response_type": "code",
	} {
		if u.Query().Get(name) != value {
			t.Errorf("wrong %s", name)
		}
	}

	// Serve signed ID tokens and rotate the public key without contacting Google.
	keys := make([]jose.JSONWebKey, 2)
	for i, kid := range []string{"first", "second"} {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = jose.JSONWebKey{Key: key, KeyID: kid, Algorithm: "RS256", Use: "sig"}
	}
	var current atomic.Int32
	var unavailable atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		if unavailable.Load() {
			http.Error(w, "upstream detail", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{keys[current.Load()].Public()}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.PostFormValue("redirect_uri") != callback || r.PostFormValue("code_verifier") != "expected-verifier" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		code := r.PostFormValue("code")
		claims := map[string]any{"iss": issuer, "sub": "alice", "aud": "client", "nonce": "nonce", "exp": time.Now().Add(time.Hour).Unix(),
			"iat": time.Now().Unix(), "email": "alice@example.test", "email_verified": true}
		key := keys[current.Load()]
		switch code {
		case "iss", "nonce", "aud", "azp":
			claims[code] = "unexpected"
		case "multi":
			claims["aud"] = []string{"client", "other"}
		case "expired":
			claims["exp"] = time.Now().Add(-time.Hour).Unix()
		case "subject":
			delete(claims, "sub")
		case "signature":
			key = keys[1]
		case "malformed":
			_, _ = w.Write([]byte("{"))
			return
		}
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := json.Marshal(claims)
		signed, err := signer.Sign(data)
		if err != nil {
			t.Error(err)
			return
		}
		raw, err := signed.CompactSerialize()
		if err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "discard", "id_token": raw})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	p.client.Transport = localGoogle{server}
	nonce := sha256.Sum256([]byte("nonce"))
	good := func() {
		id, err := p.Exchange(t.Context(), "valid", "expected-verifier", nonce[:])
		if err != nil || id.Subject != "alice" || id.Issuer != issuer || !id.EmailVerified || id.Email != "alice@example.test" {
			t.Fatalf("valid identity rejected: %v", err)
		}
	}
	good()
	for _, code := range []string{"iss", "aud", "azp", "multi", "nonce", "expired", "signature", "subject", "malformed", "pkce"} {
		t.Run(code, func(t *testing.T) {
			verifier := "expected-verifier"
			if code == "pkce" {
				verifier = "wrong"
			}
			want := identity.ErrOIDCCallback
			if code == "malformed" {
				want = identity.ErrOIDCProvider
			}
			if _, err := p.Exchange(t.Context(), code, verifier, nonce[:]); !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
		})
	}
	unavailable.Store(true)
	good() // The cached key still works during an outage.
	current.Store(1)
	if _, err := p.Exchange(t.Context(), "valid", "expected-verifier", nonce[:]); !errors.Is(err, identity.ErrOIDCProvider) {
		t.Fatalf("JWKS unavailable: got %v, want provider error", err)
	}
	unavailable.Store(false)
	good()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Exchange(ctx, "valid", "expected-verifier", nonce[:]); err == nil {
		t.Fatal("accepted cancelled request")
	}
}
