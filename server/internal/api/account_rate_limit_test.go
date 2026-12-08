package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestAccountRateLimitHTTP(t *testing.T) {
	for _, path := range []string{"/accounts", "/accounts/confirm", "/sessions"} {
		t.Run(path, func(t *testing.T) {
			server := NewServer(health.NewChecker(), nil, slog.New(slog.DiscardHandler)).WithAccounts(nil, nil)
			handler := server.Handler()
			// Malformed requests exercise the route middleware without a database.
			send := func(address, header string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, path, nil)
				req.RemoteAddr = address
				req.Header.Set("X-Area-Client-IP", header)
				res := httptest.NewRecorder()
				handler.ServeHTTP(res, req)
				return res
			}
			for range accountRequestLimit {
				if got := send("192.0.2.1:8000", "192.0.2.5").Code; got != http.StatusBadRequest {
					t.Fatalf("status within limit = %d", got)
				}
			}
			limited := send("192.0.2.1:8001", "192.0.2.6")
			if limited.Code != http.StatusTooManyRequests {
				t.Fatalf("status over limit = %d", limited.Code)
			}
			seconds, err := strconv.Atoi(limited.Header().Get("Retry-After"))
			if err != nil || seconds != int((2*accountRateWindow).Seconds()) {
				t.Fatalf("unexpected Retry-After = %q", limited.Header().Get("Retry-After"))
			}
			if got := send("192.0.2.2:8000", "192.0.2.5").Code; got != http.StatusBadRequest {
				t.Fatalf("different client status = %d", got)
			}
			server.WithTrustedProxyHeaders(true)
			if got := send("192.0.2.1:8000", "192.0.2.3").Code; got != http.StatusBadRequest {
				t.Fatalf("trusted proxy client status = %d", got)
			}
		})
	}
}

func TestAccountRateLimitCapsDistinctClients(t *testing.T) {
	server := NewServer(health.NewChecker(), nil, slog.New(slog.DiscardHandler)).WithAccounts(nil, nil)
	server.accounts.rateKeys.max = 2
	handler := server.Handler()
	for i, want := range []int{http.StatusBadRequest, http.StatusBadRequest, http.StatusTooManyRequests, http.StatusBadRequest} {
		req := httptest.NewRequest(http.MethodPost, "/accounts", nil)
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:8000", i%3+1)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("client %d: status = %d, want %d", i+1, res.Code, want)
		}
	}
}
