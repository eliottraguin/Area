package github

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

const callbackURL = "http://localhost:8000/api/oauth/github/callback"

func testProvider(t *testing.T) *oauthProvider {
	t.Helper()
	values := map[string]string{
		"AREA_GITHUB_CLIENT_ID":     "client",
		"AREA_GITHUB_CLIENT_SECRET": "test-secret",
		"AREA_GITHUB_REDIRECT_URL":  callbackURL,
		"AREA_OAUTH_RETURN_URL":     "http://localhost:8000/services",
		"AREA_OAUTH_STATE_KEY":      base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	provider, err := OAuthProvider(func(k string) string { return values[k] })
	if err != nil {
		t.Fatal(err)
	}
	return provider.(*oauthProvider)
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func withTransport(t *testing.T, f transport) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: f})
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}}
}

func TestWebAuthorization(t *testing.T) {
	provider := testProvider(t)
	u, err := url.Parse(provider.AuthorizationURL("browser-state"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "https" || u.Host != "github.com" || u.Path != "/login/oauth/authorize" ||
		q.Get("client_id") != "client" || q.Get("redirect_uri") != callbackURL || q.Get("state") != "browser-state" ||
		q.Get("scope") != "public_repo" || q.Get("code_challenge_method") != "S256" ||
		q.Has("prompt") || q.Has("access_type") || q.Has("client_secret") || q.Has("code_verifier") {
		t.Fatal("unexpected GitHub consent URL")
	}
	ctx := withTransport(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.String() != "https://github.com/login/oauth/access_token" {
			t.Fatal("wrong code exchange endpoint")
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		form := r.PostForm
		verifier := form.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if verifier == "" || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) ||
			form.Get("client_id") != "client" || form.Get("client_secret") != "test-secret" ||
			form.Get("code") != "test-code" || form.Get("redirect_uri") != callbackURL {
			t.Fatal("incorrect PKCE verifier or exchange parameters")
		}
		return response(http.StatusOK, "access_token=access&scope=read%3Auser%2Cpublic_repo&token_type=bearer"), nil
	})
	token, err := provider.ExchangeCode(ctx, "browser-state", "test-code")
	if err != nil || token.AccessToken != "access" || !token.Expiry.IsZero() || token.RefreshToken != "" {
		t.Fatalf("long-lived token exchange failed: %v", err)
	}
}

func TestExchangeFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		revoke     bool
	}{
		{"provider error", "error=bad_verification_code&error_description=sensitive", false},
		{"insufficient scope", "access_token=unused&scope=repo%3Astatus", true},
		{"missing scope", "access_token=unused", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ctx := withTransport(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return response(http.StatusOK, tc.body), nil
				}
				if !tc.revoke || calls != 2 || r.Method != http.MethodDelete {
					t.Fatal("unexpected request after failed exchange")
				}
				return response(http.StatusNoContent, ""), nil
			})
			token, err := testProvider(t).ExchangeCode(ctx, "state", "code")
			if token != nil || !errors.Is(err, connections.ErrCodeExchange) || (calls == 2) != tc.revoke {
				t.Fatalf("exchange error = %v, calls = %d", err, calls)
			}
		})
	}
}

func TestRefreshToken(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"rotation", "access_token=new&refresh_token=rotated&expires_in=3600", nil},
		{"expired", "error=bad_refresh_token", connections.ErrReconnectRequired},
		{"client misconfigured", "error=incorrect_client_credentials", connections.ErrTokenRefresh},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := withTransport(t, func(r *http.Request) (*http.Response, error) {
				if r.PostFormValue("grant_type") != "refresh_token" || r.PostFormValue("refresh_token") != "saved" {
					t.Fatal("wrong refresh form")
				}
				return response(http.StatusOK, tc.body), nil
			})
			old := &oauth2.Token{AccessToken: "expired", RefreshToken: "saved", Expiry: time.Now().Add(-time.Hour)}
			token, err := testProvider(t).RefreshToken(ctx, old)
			if !errors.Is(err, tc.want) || (err == nil && (!token.Valid() || token.AccessToken != "new" || token.RefreshToken != "rotated")) {
				t.Fatalf("unexpected refresh result: %v", err)
			}
		})
	}
}

func TestRevokeToken(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statuses  []int
		wantError bool
	}{
		{"revoked", []int{http.StatusNoContent}, false},
		{"already invalid", []int{http.StatusUnprocessableEntity, http.StatusNotFound}, false},
		{"still valid", []int{http.StatusNotFound, http.StatusOK}, true},
		{"cannot check", []int{http.StatusUnprocessableEntity, http.StatusServiceUnavailable}, true},
		{"invalid client", []int{http.StatusUnauthorized}, true},
		{"unavailable", []int{http.StatusServiceUnavailable}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ctx := withTransport(t, func(r *http.Request) (*http.Response, error) {
				id, secret, ok := r.BasicAuth()
				if !ok || id != "client" || secret != "test-secret" ||
					r.URL.String() != "https://api.github.com/applications/client/token" ||
					r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("incorrect GitHub application request")
				}
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["access_token"] != "access" {
					t.Fatal("missing access token")
				}
				if calls >= len(tc.statuses) || (calls == 0 && r.Method != http.MethodDelete) || (calls == 1 && r.Method != http.MethodPost) {
					t.Fatal("unexpected revocation request")
				}
				calls++
				return response(tc.statuses[calls-1], "sensitive"), nil
			})
			err := testProvider(t).RevokeToken(ctx, &oauth2.Token{AccessToken: "access"})
			if calls != len(tc.statuses) || (err != nil) != tc.wantError {
				t.Fatalf("revocation error = %v, calls = %d", err, calls)
			}
		})
	}
}

func TestExchangeDoesNotForwardCredentials(t *testing.T) {
	calls := 0
	ctx := withTransport(t, func(*http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			t.Fatal("code exchange followed a redirect")
		}
		res := response(http.StatusTemporaryRedirect, "")
		res.Header.Set("Location", "https://other.example.test/token")
		return res, nil
	})
	_, err := testProvider(t).ExchangeCode(ctx, "state", "test-code")
	if !errors.Is(err, connections.ErrCodeExchange) || calls != 1 {
		t.Fatalf("exchange error = %v, calls = %d", err, calls)
	}
}
