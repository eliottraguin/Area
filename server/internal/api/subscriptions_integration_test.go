package api_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

type exampleOAuthProvider struct{}

func (exampleOAuthProvider) RevokeToken(context.Context, *oauth2.Token) error { return nil }

func TestDisconnectSubscriptionHTTP(t *testing.T) {
	pool := accountTestPool(t)
	ctx := t.Context()
	hash := sha256.Sum256([]byte("disconnect-session"))
	var userID, sessionID string
	if err := pool.QueryRow(ctx, `WITH u AS (
		INSERT INTO users (email, confirmed_at) VALUES ('disconnect-http@example.test', now()) RETURNING id
	) INSERT INTO sessions (user_id, token_hash, expires_at)
	SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id::text, id::text`, hash[:]).Scan(&userID, &sessionID); err != nil {
		t.Fatal(err)
	}
	key := [32]byte{3}
	if err := connections.StoreToken(ctx, pool, key, connections.Authorization{UserID: userID, SessionID: sessionID}, "example", &oauth2.Token{AccessToken: "access", RefreshToken: "refresh"}); err != nil {
		t.Fatal(err)
	}
	handler := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithAccounts(pool, nil).WithOAuthTokenKey(key).WithOAuthProvider("example", exampleOAuthProvider{}).Handler()
	for _, expected := range []int{http.StatusNoContent, http.StatusNoContent} {
		req := httptest.NewRequest(http.MethodDelete, "/subscriptions/example", nil)
		req.Header.Set("Authorization", "Bearer disconnect-session")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != expected {
			t.Fatalf("disconnect status = %d, body = %s", res.Code, res.Body.String())
		}
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM connections WHERE user_id = $1`, userID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("connection was not deleted: count=%d, err=%v", count, err)
	}
}

func TestListSubscriptionsIsScopedToSignedInUser(t *testing.T) {
	pool := accountTestPool(t)
	ctx := t.Context()
	for _, account := range []struct{ email, session, service string }{
		{"first@example.test", "first-session", "gmail"},
		{"second@example.test", "second-session", "github"},
	} {
		hash := sha256.Sum256([]byte(account.session))
		_, err := pool.Exec(ctx, `WITH u AS (
			INSERT INTO users (email, confirmed_at) VALUES ($1, now()) RETURNING id
		), s AS (
			INSERT INTO sessions (user_id, token_hash, expires_at)
			SELECT id, $2, now() + interval '1 hour' FROM u
		)
		INSERT INTO connections (user_id, service, token_ciphertext)
		SELECT id, $3, $4 FROM u`, account.email, hash[:], account.service, []byte("secret-grant"))
		if err != nil {
			t.Fatal(err)
		}
	}
	handler := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithAccounts(pool, nil).Handler()
	req := httptest.NewRequest(http.MethodGet, "/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer first-session")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", res.Code, res.Body.String())
	}
	var result struct {
		Subscriptions []struct {
			ServiceID string `json:"service_id"`
			Status    string `json:"status"`
		} `json:"subscriptions"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Subscriptions) != 1 || result.Subscriptions[0].ServiceID != "gmail" || result.Subscriptions[0].Status != "active" || strings.Contains(res.Body.String(), "secret-grant") {
		t.Fatalf("unexpected subscriptions: %s", res.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE connections SET reconnect_required = true, reconnect_reason = 'grant_expired' WHERE service = 'gmail'`); err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"reconnect_required"`) || !strings.Contains(res.Body.String(), `"reason":"grant_expired"`) {
		t.Fatalf("unexpected reconnect response: %d %s", res.Code, res.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE connections SET reconnect_reason = 'grant_invalid' WHERE service = 'gmail'`); err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"reconnect_required"`) || !strings.Contains(res.Body.String(), `"reason":"grant_invalid"`) {
		t.Fatalf("unexpected invalid grant response: %d %s", res.Code, res.Body.String())
	}
}

func (exampleOAuthProvider) ReturnURL() string { return "http://localhost/services" }
func (exampleOAuthProvider) AuthorizationURL(state string) string {
	return "https://example.test/authorize?state=" + state
}

func (exampleOAuthProvider) ExchangeCode(_ context.Context, _, code string) (*oauth2.Token, error) {
	if code == "provider-error" {
		return nil, errors.New("sensitive-provider-response")
	}
	if code == "partial" {
		return nil, connections.ErrInsufficientScope
	}
	if code == "no-refresh" {
		return nil, connections.ErrRefreshTokenMissing
	}
	if code == "other-account" {
		return &oauth2.Token{AccessToken: "other-access", RefreshToken: "other-refresh", Expiry: time.Now().Add(time.Hour)}, nil
	}
	return &oauth2.Token{AccessToken: "private-access", RefreshToken: "private-refresh", Expiry: time.Now().Add(time.Hour)}, nil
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
	server := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithAccounts(pool, nil).WithOAuthTokenKey([32]byte{3})
	config := map[string]string{"AREA_GOOGLE_CLIENT_ID": clientID, "AREA_GOOGLE_REDIRECT_URL": redirectURL, "AREA_OAUTH_RETURN_URL": returnURL, "AREA_OAUTH_STATE_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32))}
	config["AREA_GOOGLE_CLIENT_SECRET"] = "test-secret"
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
	if u.Host != "accounts.google.com" || q.Get("client_id") != clientID || q.Get("redirect_uri") != redirectURL || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("access_type") != "offline" || q.Get("prompt") != "consent" {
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
	var secondBody struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &secondBody); err != nil {
		t.Fatal(err)
	}
	providerURL, err := url.Parse(secondBody.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	state := providerURL.Query().Get("state")
	cookies := second.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("browser proof cookie not set securely")
	}
	callback := func(withCookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/oauth/example/callback?state="+url.QueryEscape(state)+"&code=sample", nil)
		if withCookie {
			req.AddCookie(cookies[0])
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if got := callback(false).Code; got != 400 {
		t.Fatalf("callback without proof = %d", got)
	}
	completed := callback(true)
	if completed.Code != 303 || completed.Header().Get("Location") != returnURL+"?oauth=connected" {
		t.Fatalf("callback status = %d, location = %s", completed.Code, completed.Header().Get("Location"))
	}
	_, router := loadRouter(t)
	callbackRequest := httptest.NewRequest(http.MethodGet, "/oauth/example/callback?state="+url.QueryEscape(state)+"&code=sample", nil)
	route, pathParams, err := router.FindRoute(callbackRequest)
	if err != nil {
		t.Fatalf("callback is not described by the contract: %v", err)
	}
	if err := openapi3filter.ValidateResponse(t.Context(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: callbackRequest, Route: route, PathParams: pathParams},
		Status:                 completed.Code,
		Header:                 completed.Header(),
		Body:                   io.NopCloser(bytes.NewReader(completed.Body.Bytes())),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}); err != nil {
		t.Fatalf("callback response does not match the contract: %v", err)
	}
	if got := callback(true).Code; got != 400 {
		t.Fatalf("replayed callback = %d", got)
	}
	var ciphertext []byte
	if err := pool.QueryRow(t.Context(), `SELECT token_ciphertext FROM connections WHERE service = 'example'`).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ciphertext), "private-access") || strings.Contains(string(ciphertext), "private-refresh") {
		t.Fatal("grant stored in clear text")
	}
	var userID string
	if err := pool.QueryRow(t.Context(), `SELECT id::text FROM users WHERE email = 'oauth@example.test'`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	tokenKey := [32]byte{3}
	decoded, err := connections.DecryptToken(tokenKey, userID, "example", ciphertext)
	if err != nil || decoded.AccessToken != "private-access" || decoded.RefreshToken != "private-refresh" {
		t.Fatalf("connections module could not decrypt stored grant: %v", err)
	}
	block, err := aes.NewCipher(tokenKey[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, ciphertext[1:1+gcm.NonceSize()], ciphertext[1+gcm.NonceSize():], []byte(userID+":example"))
	if err != nil {
		t.Fatal(err)
	}
	var saved oauth2.Token
	if err := json.Unmarshal(plain, &saved); err != nil || saved.AccessToken != "private-access" || saved.RefreshToken != "private-refresh" {
		t.Fatalf("stored grant invalid: %v", err)
	}
	tampered := append([]byte(nil), ciphertext...)
	tampered[len(tampered)-1] ^= 1
	if _, err := gcm.Open(nil, tampered[1:1+gcm.NonceSize()], tampered[1+gcm.NonceSize():], []byte(userID+":example")); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	if _, err := gcm.Open(nil, ciphertext[1:1+gcm.NonceSize()], ciphertext[1+gcm.NonceSize():], []byte(userID+":other")); err == nil {
		t.Fatal("grant accepted for another service")
	}

	deniedStart := send("example", token, `{"return_url":"http://localhost/services"}`)
	if err := json.Unmarshal(deniedStart.Body.Bytes(), &secondBody); err != nil {
		t.Fatal(err)
	}
	deniedURL, err := url.Parse(secondBody.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	deniedReq := httptest.NewRequest(http.MethodGet, "/oauth/example/callback?state="+url.QueryEscape(deniedURL.Query().Get("state"))+"&error=access_denied", nil)
	deniedReq.AddCookie(deniedStart.Result().Cookies()[0])
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, deniedReq)
	if denied.Code != 303 || denied.Header().Get("Location") != returnURL+"?oauth=denied" {
		t.Fatalf("denied callback = %d", denied.Code)
	}
	startAgain := func() (string, *http.Cookie) {
		t.Helper()
		res := send("example", token, `{"return_url":"http://localhost/services"}`)
		var result struct {
			AuthorizationURL string `json:"authorization_url"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		parsed, err := url.Parse(result.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		return parsed.Query().Get("state"), res.Result().Cookies()[0]
	}
	callbackWith := func(state, code string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/oauth/example/callback?state="+url.QueryEscape(state)+"&code="+url.QueryEscape(code), nil)
		req.AddCookie(cookie)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	state, cookie := startAgain()
	if got := callbackWith(state, "provider-error", cookie); got.Code != 502 || strings.Contains(got.Body.String(), "sensitive-provider-response") {
		t.Fatalf("provider failure status = %d", got.Code)
	}
	state, cookie = startAgain()
	partial := callbackWith(state, "partial", cookie)
	if partial.Code != http.StatusSeeOther || partial.Header().Get("Location") != returnURL+"?oauth=insufficient_scope" {
		t.Fatalf("partial consent: %d %q", partial.Code, partial.Header().Get("Location"))
	}
	if replay := callbackWith(state, "sample", cookie); replay.Code != http.StatusBadRequest {
		t.Fatal("partial consent did not consume state")
	}
	state, cookie = startAgain()
	reconnect := callbackWith(state, "no-refresh", cookie)
	if reconnect.Code != 303 || reconnect.Header().Get("Location") != returnURL+"?oauth=reconnect_required" {
		t.Fatalf("reconnect status = %d, location = %s", reconnect.Code, reconnect.Header().Get("Location"))
	}
	if err := pool.QueryRow(t.Context(), `SELECT token_ciphertext FROM connections WHERE service = 'example'`).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	plain, err = gcm.Open(nil, ciphertext[1:1+gcm.NonceSize()], ciphertext[1+gcm.NonceSize():], []byte(userID+":example"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(plain, &saved); err != nil || saved.AccessToken != "private-access" || saved.RefreshToken != "private-refresh" {
		t.Fatalf("previous grant changed after missing refresh token: %v", err)
	}
	state, cookie = startAgain()
	if got := callbackWith(state, "other-account", cookie).Code; got != 303 {
		t.Fatalf("switch account status = %d", got)
	}
	if err := pool.QueryRow(t.Context(), `SELECT token_ciphertext FROM connections WHERE service = 'example'`).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	plain, err = gcm.Open(nil, ciphertext[1:1+gcm.NonceSize()], ciphertext[1+gcm.NonceSize():], []byte(userID+":example"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(plain, &saved); err != nil || saved.AccessToken != "other-access" || saved.RefreshToken != "other-refresh" {
		t.Fatalf("switched account grant invalid: %v", err)
	}
	state, cookie = startAgain()
	if _, err := pool.Exec(t.Context(), `UPDATE sessions SET revoked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if got := callbackWith(state, "sample", cookie).Code; got != 400 {
		t.Fatalf("revoked session callback = %d", got)
	}
}
