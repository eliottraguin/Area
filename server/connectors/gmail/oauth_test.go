package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExchangeUsesOriginalPKCEVerifier(t *testing.T) {
	var received string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		received = r.Form.Get("code_verifier")
		if r.Form.Get("code") != "test-code" {
			t.Error("incorrect code")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"access","refresh_token":"refresh","token_type":"Bearer"}`))}, nil
	})}
	provider := &oauthProvider{config: oauth2.Config{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://example.test/authorize", TokenURL: "https://example.test/token", AuthStyle: oauth2.AuthStyleInParams}}, stateKey: [32]byte{1}}
	state := "test-state"
	authorizationURL, err := url.Parse(provider.AuthorizationURL(state))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	token, err := provider.ExchangeCode(ctx, state, "test-code")
	if err != nil {
		t.Fatal(err)
	}
	challenge := sha256.Sum256([]byte(received))
	if received == "" || authorizationURL.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) {
		t.Fatal("exchanged verifier does not match the authorization challenge")
	}
	if token.AccessToken != "access" || token.RefreshToken != "refresh" {
		t.Fatal("tokens missing from provider response")
	}
}

func TestRefreshTokenUsesGoogleGrant(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "saved-refresh" {
			t.Error("incorrect refresh request")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"renewed","expires_in":3600}`))}, nil
	})}
	provider := &oauthProvider{config: oauth2.Config{ClientID: "client", ClientSecret: "secret", Endpoint: oauth2.Endpoint{TokenURL: "https://example.test/token", AuthStyle: oauth2.AuthStyleInParams}}}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	token, err := provider.RefreshToken(ctx, &oauth2.Token{AccessToken: "expired", RefreshToken: "saved-refresh", Expiry: time.Now().Add(-time.Hour)})
	if err != nil || token.AccessToken != "renewed" || token.RefreshToken != "saved-refresh" {
		t.Fatalf("refresh failed: %v", err)
	}
}

func TestExchangeRequiresClientSecret(t *testing.T) {
	provider := &oauthProvider{config: oauth2.Config{ClientID: "client"}}
	if _, err := provider.ExchangeCode(context.Background(), "state", "code"); err == nil {
		t.Fatal("expected missing client secret to be rejected")
	}
}

func TestExchangeDoesNotRetryAnAuthorizationCode(t *testing.T) {
	config := map[string]string{
		"AREA_GOOGLE_CLIENT_ID": "client", "AREA_GOOGLE_CLIENT_SECRET": "secret",
		"AREA_OAUTH_STATE_KEY":     base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_GOOGLE_REDIRECT_URL": "http://localhost/callback", "AREA_OAUTH_RETURN_URL": "http://localhost/services",
	}
	provider, err := OAuthProvider(func(key string) string { return config[key] })
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("client_id") != "client" || r.Form.Get("client_secret") != "secret" {
			t.Error("Google client credentials missing from form")
		}
		return nil, errors.New("response lost")
	})}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	_, err = provider.(connections.OAuthCodeExchanger).ExchangeCode(ctx, "state", "code")
	if err == nil || calls != 1 {
		t.Fatalf("exchange error = %v, requests = %d, want one failed request", err, calls)
	}
}

func TestExchangeRejectsMissingRefreshToken(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"access","token_type":"Bearer"}`))}, nil
	})}
	provider := &oauthProvider{config: oauth2.Config{ClientID: "client", ClientSecret: "secret", Endpoint: oauth2.Endpoint{TokenURL: "https://example.test/token", AuthStyle: oauth2.AuthStyleInParams}}}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	if _, err := provider.ExchangeCode(ctx, "state", "code"); !errors.Is(err, connections.ErrRefreshTokenMissing) {
		t.Fatalf("expected missing refresh token error, got %v", err)
	}
}

func TestRevokeToken(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.String() != "https://oauth2.googleapis.com/revoke" {
			t.Error("incorrect revocation endpoint")
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("token") != "refresh-secret" {
			t.Error("refresh token missing from revocation form")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	if err := (&oauthProvider{}).RevokeToken(ctx, &oauth2.Token{AccessToken: "access-secret", RefreshToken: "refresh-secret"}); err != nil {
		t.Fatal(err)
	}
}

func TestRevokeTokenErrorResponses(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{"already invalid", http.StatusBadRequest, `{"error":"invalid_token"}`, false},
		{"other bad request", http.StatusBadRequest, `{"error":"invalid_client"}`, true},
		{"unreadable bad request", http.StatusBadRequest, `invalid`, true},
		{"provider unavailable", http.StatusServiceUnavailable, `{"error":"invalid_token"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
			err := (&oauthProvider{}).RevokeToken(ctx, &oauth2.Token{RefreshToken: "secret"})
			if (err != nil) != tc.wantError {
				t.Fatalf("got error %v, wantError %t", err, tc.wantError)
			}
		})
	}
}
