package api_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func accountTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	rawURL := os.Getenv("AREA_TEST_DATABASE_URL")
	if rawURL == "" {
		t.Skip("AREA_TEST_DATABASE_URL is not set")
	}
	admin, err := database.Open(t.Context(), rawURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	name := "area_http_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.WithoutCancel(t.Context()), "DROP DATABASE "+identifier+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	testURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	testURL.Path = "/" + name
	params := testURL.Query()
	params.Del("dbname")
	params.Del("database")
	testURL.RawQuery = params.Encode()
	runtimeURL := testURL.String()
	if err := database.MigrateUp(t.Context(), runtimeURL, admin.Config().ConnConfig.User, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestAccountHTTPFlow(t *testing.T) {
	pool := accountTestPool(t)
	var logs bytes.Buffer
	codes := make(map[string]string)
	send := func(_ context.Context, address, code string, _ time.Time) error {
		if _, exists := codes[address]; exists {
			t.Fatal("duplicate confirmation delivery")
		}
		codes[address] = code
		return nil
	}
	var pending []identity.ConfirmationDelivery
	enqueue := func(_ context.Context, _ pgx.Tx, delivery identity.ConfirmationDelivery, _ time.Time) error {
		pending = append(pending, delivery)
		return nil
	}
	deliver := func() {
		t.Helper()
		if len(pending) != 1 {
			t.Fatalf("pending confirmations = %d, want 1", len(pending))
		}
		if err := identity.DeliverConfirmation(t.Context(), pool, pending[0], "641302", time.Now, send); err != nil {
			t.Fatalf("deliver: %v", err)
		}
		pending = nil
	}
	handler := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewJSONHandler(&logs, nil))).WithAccounts(pool, enqueue).Handler()
	_, router := loadRouter(t)

	var ordinaryResponses bytes.Buffer
	request := func(method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got status %d, want %d", method, path, rec.Code, want)
		}
		route, params, err := router.FindRoute(req)
		if err != nil {
			t.Fatalf("find contract operation: %v", err)
		}
		if err := openapi3filter.ValidateResponse(t.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params},
			Status:                 rec.Code,
			Header:                 rec.Header(),
			Body:                   io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
			Options:                &openapi3filter.Options{IncludeResponseStatus: true},
		}); err != nil {
			t.Fatalf("%s %s response breaks the OpenAPI contract: %v", method, path, err)
		}
		if want != http.StatusCreated {
			ordinaryResponses.Write(rec.Body.Bytes())
		}
		return rec
	}

	const ada = "ada@example.test"
	const grace = "grace@example.test"
	const expired = "expired@example.test"
	const password = "disposable account password"
	credentials := func(email string) string {
		body, err := json.Marshal(api.Credentials{Email: email, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	confirmation := func(email, code string) string {
		body, err := json.Marshal(api.Confirmation{Email: email, Code: code, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}

	request(http.MethodPost, "/accounts", credentials("invalid-email"), "", http.StatusUnprocessableEntity)
	request(http.MethodPost, "/accounts", credentials(ada), "", http.StatusAccepted)
	request(http.MethodPost, "/accounts", credentials("ADA@example.test"), "", http.StatusAccepted)
	early := request(http.MethodPost, "/sessions", credentials(ada), "", http.StatusUnauthorized)
	unknown := request(http.MethodPost, "/sessions", credentials("unknown@example.test"), "", http.StatusUnauthorized)
	if early.Body.String() != unknown.Body.String() {
		t.Fatal("sign-in errors disclose whether the account exists")
	}
	deliver()
	wrongCode := "000000"
	if wrongCode == codes[ada] {
		wrongCode = "000001"
	}
	request(http.MethodPost, "/accounts/confirm", confirmation(ada, wrongCode), "", http.StatusUnprocessableEntity)
	request(http.MethodPost, "/accounts/confirm", confirmation(ada, codes[ada]), "", http.StatusNoContent)
	request(http.MethodPost, "/accounts/confirm", confirmation(ada, codes[ada]), "", http.StatusUnprocessableEntity)
	request(http.MethodPost, "/accounts", credentials(grace), "", http.StatusAccepted)
	deliver()
	request(http.MethodPost, "/accounts/confirm", confirmation(grace, codes[grace]), "", http.StatusNoContent)
	request(http.MethodPost, "/accounts", credentials(expired), "", http.StatusAccepted)
	deliver()
	if _, err := pool.Exec(t.Context(), `UPDATE account_confirmations SET expires_at = now() - interval '1 minute'
		WHERE user_id = (SELECT id FROM users WHERE email = $1)`, expired); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, "/accounts/confirm", confirmation(expired, codes[expired]), "", http.StatusUnprocessableEntity)

	signIn := func(email string) api.Session {
		t.Helper()
		rec := request(http.MethodPost, "/sessions", credentials(email), "", http.StatusCreated)
		var session api.Session
		if err := json.Unmarshal(rec.Body.Bytes(), &session); err != nil || session.Token == "" {
			t.Fatal("expected an opaque session in the login response")
		}
		if session.Account.Email != email || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("expected the signed-in account and no-store for its session")
		}
		if bytes.Contains(rec.Body.Bytes(), []byte(password)) {
			t.Fatal("login response contains the password")
		}
		return session
	}

	adaSession := signIn(ada)
	graceSession := signIn(grace)
	if adaSession.Account.Id == graceSession.Account.Id || adaSession.Token == graceSession.Token {
		t.Fatal("expected distinct accounts and session tokens")
	}
	for _, session := range []api.Session{adaSession, graceSession} {
		rec := request(http.MethodGet, "/account", "", session.Token, http.StatusOK)
		var account api.Account
		if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil || account != session.Account {
			t.Fatal("protected endpoint did not return only the authenticated account")
		}
	}
	request(http.MethodGet, "/account", "", "invalid-token", http.StatusUnauthorized)
	request(http.MethodDelete, "/sessions/current", "", adaSession.Token, http.StatusNoContent)
	revoked := request(http.MethodGet, "/account", "", adaSession.Token, http.StatusUnauthorized)
	if revoked.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatal("expected a Bearer challenge for the revoked session")
	}
	request(http.MethodGet, "/account", "", graceSession.Token, http.StatusOK)
	if _, err := pool.Exec(t.Context(), `UPDATE sessions SET expires_at = now() - interval '1 minute'
		WHERE user_id = $1`, graceSession.Account.Id.String()); err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, "/account", "", graceSession.Token, http.StatusUnauthorized)

	for _, secret := range []string{password, codes[ada], codes[grace], codes[expired], adaSession.Token, graceSession.Token} {
		if secret == "" || logValuesContain(t, logs.Bytes(), secret) || bytes.Contains(ordinaryResponses.Bytes(), []byte(secret)) {
			t.Fatal("secret missing from fixture or leaked through logs or API responses")
		}
	}
}

// Check full log values while excluding the timestamp emitted by slog.
func logValuesContain(t *testing.T, logs []byte, secret string) bool {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(logs))
	for scanner.Scan() {
		var record map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			t.Fatalf("decode log record: %v", err)
		}
		for key, value := range record {
			if key != slog.TimeKey && logValueContains(value, secret) {
				return true
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read log records: %v", err)
	}
	return false
}

func logValueContains(value any, secret string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, secret)
	case []any:
		for _, item := range value {
			if logValueContains(item, secret) {
				return true
			}
		}
	case map[string]any:
		for _, item := range value {
			if logValueContains(item, secret) {
				return true
			}
		}
	}
	return false
}

func TestLogValuesContainEmbeddedSecret(t *testing.T) {
	logs := []byte(`{"time":"2026-12-08T12:00:00Z","request":{"authorization":"Bearer disposable-session-token","data":["password: a \"quoted\" value"]}}`)
	if !logValuesContain(t, logs, "disposable-session-token") {
		t.Fatal("secret embedded in a log value was missed")
	}
	if !logValuesContain(t, logs, `a "quoted" value`) {
		t.Fatal("secret escaped in a log value was missed")
	}
}
