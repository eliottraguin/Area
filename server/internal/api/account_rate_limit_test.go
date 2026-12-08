package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestAccountRateLimit(t *testing.T) {
	limiter := accountRateLimit{counts: make(map[accountRateKey]int)}
	now := time.Now()
	key := accountRateKey{route: "/sessions", address: netip.MustParseAddr("192.0.2.1")}
	for range accountRequestLimit {
		if wait := limiter.retryAfter(key, now); wait != 0 {
			t.Fatalf("request within limit rejected for %s", wait)
		}
	}
	if wait := limiter.retryAfter(key, now); wait != accountRateWindow {
		t.Fatalf("retry delay = %s, want %s", wait, accountRateWindow)
	}
	if wait := limiter.retryAfter(key, now.Add(accountRateWindow)); wait != 0 {
		t.Fatalf("new window rejected for %s", wait)
	}
}

func TestAccountRateLimitHTTP(t *testing.T) {
	for _, path := range []string{"/accounts", "/sessions"} {
		t.Run(path, func(t *testing.T) {
			server := NewServer(health.NewChecker(), nil, slog.New(slog.DiscardHandler)).WithAccounts(nil)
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
			if err != nil || seconds < 1 || seconds > 60 {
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
