package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

type githubTransport func(*http.Request) (*http.Response, error)

func (f githubTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGitHubSubscriptionHTTP(t *testing.T) {
	pool := accountTestPool(t)
	hash := sha256.Sum256([]byte("github-session"))
	var userID string
	err := pool.QueryRow(t.Context(), `WITH u AS (
		INSERT INTO users (email, confirmed_at) VALUES ('github@example.test', now()) RETURNING id
	) INSERT INTO sessions (user_id, token_hash, expires_at)
	SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id::text`, hash[:]).Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"AREA_GITHUB_CLIENT_ID":     "client",
		"AREA_GITHUB_CLIENT_SECRET": "client-secret",
		"AREA_GITHUB_REDIRECT_URL":  "http://localhost/api/oauth/github/callback",
		"AREA_OAUTH_RETURN_URL":     "http://localhost/services",
		"AREA_OAUTH_STATE_KEY":      base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	providers, err := connectors.OAuthProviders(func(name string) string { return values[name] })
	if err != nil || len(providers) != 1 || providers["github"] == nil {
		t.Fatalf("GitHub-only configuration failed: %v", err)
	}
	key := [32]byte{3}
	var logs bytes.Buffer
	handler := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(&logs, nil))).
		WithAccounts(pool, nil).WithOAuthTokenKey(key).WithOAuthProvider("github", providers["github"]).Handler()
	exchanges, deletes := 0, 0
	client := &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.String() {
		case "POST https://github.com/login/oauth/access_token":
			exchanges++
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"access_token":"github-private","scope":"public_repo","token_type":"bearer"}`))}, nil
		case "DELETE https://api.github.com/applications/client/token":
			deletes++
			if deletes == 1 {
				return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
		default:
			t.Fatal("unexpected external request")
			return nil, nil
		}
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	send := func(method, path, body string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		} else {
			req.Header.Set("Authorization", "Bearer github-session")
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s status = %d, want %d", method, res.Code, want)
		}
		for _, secret := range []string{"github-private", "client-secret", "test-code"} {
			if strings.Contains(res.Body.String(), secret) || strings.Contains(logs.String(), secret) || strings.Contains(res.Header().Get("Location"), secret) {
				t.Fatal("OAuth credentials leaked")
			}
		}
		return res
	}

	const path = "/subscriptions/github"
	start := send(http.MethodPut, path, `{"return_url":"http://localhost/services"}`, nil, http.StatusAccepted)
	var consent api.Consent
	if err := json.Unmarshal(start.Body.Bytes(), &consent); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(consent.AuthorizationUrl)
	if err != nil || u.Host != "github.com" || u.Query().Get("state") == "" {
		t.Fatal("missing GitHub authorization URL")
	}
	cookies := start.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing browser proof")
	}
	callback := "/oauth/github/callback?code=test-code&state=" + url.QueryEscape(u.Query().Get("state"))
	done := send(http.MethodGet, callback, "", cookies[0], http.StatusSeeOther)
	if done.Header().Get("Location") != values["AREA_OAUTH_RETURN_URL"]+"?oauth=connected" {
		t.Fatal("unexpected callback redirect")
	}
	send(http.MethodGet, callback, "", cookies[0], http.StatusBadRequest)
	token, err := connections.AccessToken(ctx, pool, key, userID, "github", nil)
	if err != nil || token.AccessToken != "github-private" {
		t.Fatalf("cannot load stored GitHub token: %v", err)
	}
	send(http.MethodDelete, path, "", nil, http.StatusBadGateway)
	list := send(http.MethodGet, "/subscriptions", "", nil, http.StatusOK)
	if !strings.Contains(list.Body.String(), `"service_id":"github"`) || !strings.Contains(list.Body.String(), `"status":"active"`) {
		t.Fatal("failed revocation lost the GitHub connection")
	}
	send(http.MethodDelete, path, "", nil, http.StatusNoContent)
	list = send(http.MethodGet, "/subscriptions", "", nil, http.StatusOK)
	if strings.Contains(list.Body.String(), "github") || exchanges != 1 || deletes != 2 {
		t.Fatalf("unexpected subscription after disconnect, exchanges=%d deletes=%d", exchanges, deletes)
	}
}
