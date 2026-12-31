package api_test

import (
	"crypto/sha256"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func modelSession(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	pool := accountTestPool(t)
	hash := sha256.Sum256([]byte("model-session"))
	var userID string
	if err := pool.QueryRow(t.Context(), `WITH u AS (
		INSERT INTO users (email, confirmed_at) VALUES ('model@example.test', now()) RETURNING id
	) INSERT INTO sessions (user_id, token_hash, expires_at)
	SELECT id, $1, now() + interval '1 hour' FROM u RETURNING user_id::text`, hash[:]).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	return pool, userID
}

func call(t *testing.T, handler http.Handler, method, path, body string, status int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer model-session")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != status {
		t.Fatalf("%s %s %s: status %d, want %d: %s", method, path, body, res.Code, status, res.Body)
	}
	return res.Body.String()
}

func TestAPIKeySubscriptions(t *testing.T) {
	pool, userID := modelSession(t)
	services, err := connectors.EnabledCatalogue(func(k string) string {
		return map[string]string{"AREA_AI_PROVIDERS": "claude,ollama"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	key := [32]byte{5}
	var logs strings.Builder
	server := api.NewServer(health.NewChecker(), services, slog.New(slog.NewTextHandler(&logs, nil))).
		WithAccounts(pool, nil).WithWorkflows(pool).WithOAuthTokenKey(key).
		WithKeyServices(connectors.KeyServices())
	handler := server.Handler()

	listed := call(t, handler, http.MethodGet, "/services", "", http.StatusOK)
	for _, want := range []string{`"connection":"api_key"`, `"connection":"none"`} {
		if !strings.Contains(listed, want) {
			t.Fatalf("catalogue lacks %s", want)
		}
	}

	const secret = "sk-test-very-secret"
	for _, body := range []string{`{}`, `{"api_key":""}`, `{"api_key":"with space"}`, `{"api_key":"a\nb"}`, `{"api_key":"` + strings.Repeat("a", 513) + `"}`} {
		call(t, handler, http.MethodPut, "/subscriptions/claude", body, http.StatusUnprocessableEntity)
	}
	// A service without account takes no key.
	call(t, handler, http.MethodPut, "/subscriptions/ollama", `{"api_key":"`+secret+`"}`, http.StatusUnprocessableEntity)

	for range 2 {
		answer := call(t, handler, http.MethodPut, "/subscriptions/claude", `{"api_key":"`+secret+`"}`, http.StatusOK)
		if strings.Contains(answer, secret) {
			t.Fatal("the key is returned")
		}
	}
	call(t, handler, http.MethodPut, "/subscriptions/ollama", `{}`, http.StatusOK)

	var ciphertext []byte
	if err := pool.QueryRow(t.Context(), `SELECT token_ciphertext FROM connections WHERE user_id=$1 AND service='claude'`, userID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	token, err := connections.DecryptToken(key, userID, "claude", ciphertext)
	if err != nil || token.AccessToken != secret || strings.Contains(string(ciphertext), secret) {
		t.Fatal("the key is not stored encrypted", err)
	}
	// The worker reads the key back for the run's owner: it never expires.
	read, err := connections.AccessToken(t.Context(), pool, key, userID, "claude", nil)
	if err != nil || read.AccessToken != secret {
		t.Fatal("the worker cannot read the key", err)
	}
	listed = call(t, handler, http.MethodGet, "/subscriptions", "", http.StatusOK)
	if !strings.Contains(listed, `"claude"`) || !strings.Contains(listed, `"ollama"`) || strings.Contains(listed, secret) {
		t.Fatal(listed)
	}

	// Both services now pass the subscription check of a workflow.
	saved := call(t, handler, http.MethodPost, "/workflows", `{"name":"n","trigger":{"id":"mail","service_id":"gmail","capability_id":"message.received","parameters":{}},
		"reactions":[{"id":"sum","service_id":"claude","capability_id":"summarize","parameters":{"text":"{{ mail.body }}"}},
		{"id":"reply","service_id":"ollama","capability_id":"draft_reply","parameters":{"text":"{{ sum.summary }}"}}]}`, http.StatusUnprocessableEntity)
	if strings.Contains(saved, `"sum"`) || strings.Contains(saved, `"reply"`) {
		t.Fatalf("a connected model service is refused: %s", saved)
	}

	// A provider the administrator turned off can still be disconnected.
	disabled := api.NewServer(health.NewChecker(), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithAccounts(pool, nil).WithKeyServices(connectors.KeyServices()).Handler()
	call(t, disabled, http.MethodDelete, "/subscriptions/claude", "", http.StatusNoContent)
	call(t, handler, http.MethodDelete, "/subscriptions/ollama", "", http.StatusNoContent)
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM connections WHERE user_id=$1`, userID).Scan(&count); err != nil || count != 0 {
		t.Fatal("connection kept", count, err)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatal("the key was logged")
	}
}
