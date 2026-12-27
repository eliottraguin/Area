package slack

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

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
)

type oauthTransport func(*http.Request) (*http.Response, error)

func (f oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func testOAuth(t *testing.T) *oauthProvider {
	t.Helper()
	values := map[string]string{
		"AREA_SLACK_CLIENT_ID": "id", "AREA_SLACK_CLIENT_SECRET": "secret",
		"AREA_SLACK_REDIRECT_URL": "https://example.test/api/oauth/slack/callback",
		"AREA_OAUTH_RETURN_URL":   "https://example.test/services",
		"AREA_OAUTH_STATE_KEY":    base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	p, err := newOAuthProvider(func(key string) string { return values[key] })
	if err != nil || p == nil {
		t.Fatalf("provider: %v", err)
	}
	return p
}

func oauthContext(t *testing.T, response string, check func(*http.Request)) context.Context {
	t.Helper()
	client := &http.Client{Transport: oauthTransport(func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		check(req)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	return context.WithValue(t.Context(), oauth2.HTTPClient, client)
}

func TestUserOAuthExchange(t *testing.T) {
	p := testOAuth(t)
	authorization, err := url.Parse(p.AuthorizationURL("state"))
	if err != nil || authorization.Query().Get("user_scope") != "chat:write,channels:history,groups:history" || authorization.Query().Get("scope") != "" {
		t.Fatalf("incorrect Slack authorization: %v", err)
	}
	response := `{"ok":true,"team":{"id":"T1"},"authed_user":{"id":"U1","scope":"groups:history, chat:write,channels:history","access_token":"user-token","refresh_token":"user-refresh","expires_in":43200}}`
	ctx := oauthContext(t, response, func(req *http.Request) {
		challenge := sha256.Sum256([]byte(req.Form.Get("code_verifier")))
		if req.Form.Get("code") != "code" || authorization.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) {
			t.Error("code or PKCE verifier mismatch")
		}
	})
	token, err := p.ExchangeCode(ctx, "state", "code")
	if err != nil || token.AccessToken != "user-token" || token.RefreshToken != "user-refresh" || token.Extra("area_shared_identity") != (connections.SharedIdentity{Tenant: "T1", Subject: "U1"}) {
		t.Fatalf("user exchange failed: %v", err)
	}
}

func TestUserOAuthRejectsIncompleteGrant(t *testing.T) {
	p := testOAuth(t)
	for _, response := range []string{`{"ok":false,"error":"invalid_code"}`, `{"ok":true,"team":{"id":"T1"},"authed_user":{"id":"U1","access_token":"token"}}`} {
		ctx := oauthContext(t, response, func(*http.Request) {})
		if _, err := p.ExchangeCode(ctx, "state", "code"); !errors.Is(err, connections.ErrCodeExchange) {
			t.Fatalf("got %v, want exchange error", err)
		}
	}
}

func TestUserOAuthRefresh(t *testing.T) {
	p := testOAuth(t)
	ctx := oauthContext(t, `{"ok":true,"access_token":"new","refresh_token":"next","expires_in":43200}`, func(req *http.Request) {
		if req.Form.Get("grant_type") != "refresh_token" || req.Form.Get("refresh_token") != "old" {
			t.Error("incorrect refresh")
		}
	})
	token, err := p.RefreshToken(ctx, &oauth2.Token{RefreshToken: "old"})
	if err != nil || token.AccessToken != "new" || token.RefreshToken != "next" {
		t.Fatalf("refresh failed: %v", err)
	}
	ctx = oauthContext(t, `{"ok":false,"error":"invalid_refresh_token"}`, func(*http.Request) {})
	if _, err := p.RefreshToken(ctx, &oauth2.Token{RefreshToken: "old"}); !errors.Is(err, connections.ErrReconnectRequired) {
		t.Fatalf("invalid refresh: %v", err)
	}
}

func TestRevokeToken(t *testing.T) {
	p := testOAuth(t)
	for _, tc := range []struct {
		name, response string
		wantErr        error
	}{
		{"revoked", `{"ok":true,"revoked":true}`, nil},
		{"already revoked", `{"ok":false,"error":"token_revoked"}`, nil},
		{"expired", `{"ok":false,"error":"token_expired"}`, nil},
		{"unconfirmed", `{"ok":true,"revoked":false}`, connections.ErrRevocationFailed},
		{"ambiguous authentication error", `{"ok":false,"error":"invalid_auth"}`, connections.ErrRevocationFailed},
		{"provider failure", `{"ok":false,"error":"internal_error"}`, connections.ErrRevocationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ctx := oauthContext(t, tc.response, func(req *http.Request) {
				calls++
				if req.Method != http.MethodPost || req.URL.String() != "https://slack.com/api/auth.revoke" ||
					req.PostForm.Get("token") != "access" {
					t.Error("unexpected Slack revocation request")
				}
			})
			err := p.RevokeToken(ctx, &oauth2.Token{AccessToken: "access", RefreshToken: "refresh"})
			if calls != 1 || !errors.Is(err, tc.wantErr) {
				t.Fatalf("revocation calls=%d, error=%v, want %v", calls, err, tc.wantErr)
			}
		})
	}
}

func TestUserOAuthRejectsPartialConsent(t *testing.T) {
	p := testOAuth(t)
	for _, scope := range []string{"", "chat:write", "channels:history,groups:history", "chat:write,channels:history", "chat:write,groups:history", "chat:write,groups:history,channels:history.extra"} {
		response := `{"ok":true,"team":{"id":"T1"},"authed_user":{"id":"U1","scope":"` + scope + `","access_token":"access","refresh_token":"refresh","expires_in":43200}}`
		ctx := oauthContext(t, response, func(*http.Request) {})
		if token, err := p.ExchangeCode(ctx, "state", "code"); !errors.Is(err, connections.ErrInsufficientScope) || token != nil {
			t.Errorf("scope %q: expected incomplete consent, got %v", scope, err)
		}
	}
}

func TestMissingSlackCredentials(t *testing.T) {
	p := testOAuth(t)
	for _, token := range []*oauth2.Token{nil, {}} {
		if _, err := p.RefreshToken(t.Context(), token); !errors.Is(err, connections.ErrReconnectRequired) {
			t.Fatalf("missing refresh token: %v", err)
		}
		if err := p.RevokeToken(t.Context(), token); !errors.Is(err, connections.ErrRevocationFailed) {
			t.Fatalf("missing access token: %v", err)
		}
	}
}
