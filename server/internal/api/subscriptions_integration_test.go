package api_test

import (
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

	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

type exampleOAuthProvider struct{}

func (exampleOAuthProvider) ReturnURL() string { return "http://localhost/services" }
func (exampleOAuthProvider) AuthorizationURL(state string) string {
	return "https://example.test/authorize?state=" + state
}

func TestStartGmailAuthorization(t *testing.T) {
	pool := accountTestPool(t)
	token := "test-session-token"
	hash := sha256.Sum256([]byte(token))
	_, err := pool.Exec(t.Context(), `WITH u AS (
		INSERT INTO users (email, confirmed_at) VALUES ('oauth@example.test', now()) RETURNING id
	) INSERT INTO sessions (user_id, token_hash, expires_at)
	SELECT id, $1, now() + interval '1 hour' FROM u`, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	const clientID, redirectURL, returnURL = "test-client", "http://localhost/api/oauth/gmail/callback", "http://localhost/services"
	server := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithAccounts(pool, nil)
	config := map[string]string{"AREA_GOOGLE_CLIENT_ID": clientID, "AREA_GOOGLE_REDIRECT_URL": redirectURL, "AREA_OAUTH_RETURN_URL": returnURL, "AREA_OAUTH_STATE_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32))}
	provider, err := gmail.OAuthProvider(func(key string) string { return config[key] })
	if err != nil {
		t.Fatal(err)
	}
	server.WithOAuthProvider("gmail", provider)
	server.WithOAuthProvider("example", exampleOAuthProvider{})
	handler := server.Handler()
	send := func(service, bearer, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/subscriptions/"+service, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if got := send("gmail", "", `{"return_url":"http://localhost/services"}`).Code; got != 401 {
		t.Fatalf("anonymous status = %d", got)
	}
	if got := send("gmail", token, `{"return_url":"https://evil.example/"}`).Code; got != 422 {
		t.Fatalf("invalid return status = %d", got)
	}
	res := send("gmail", token, `{"return_url":"http://localhost/services"}`)
	if res.Code != 202 {
		t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
	}
	var body struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(body.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "accounts.google.com" || q.Get("client_id") != clientID || q.Get("redirect_uri") != redirectURL || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("access_type") != "offline" {
		t.Fatalf("unexpected authorization URL")
	}
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM oauth_states WHERE service = 'gmail' AND return_url = $1`, returnURL).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stored states = %d, error = %v", count, err)
	}
	second := send("example", token, `{"return_url":"http://localhost/services"}`)
	if second.Code != 202 || !strings.Contains(second.Body.String(), "example.test") {
		t.Fatalf("second provider status = %d", second.Code)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM oauth_states WHERE service = 'example'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("second provider states = %d, error = %v", count, err)
	}
}
