package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestPasswordCapacity(t *testing.T) {
	server := NewServer(health.NewChecker(), nil, slog.New(slog.DiscardHandler)).WithAccounts(nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if server.accounts.admit(ctx) {
		t.Fatal("accepted canceled request")
	}
	for range cap(server.accounts.slots) {
		if !server.accounts.admit(t.Context()) {
			t.Fatal("could not reserve available slot")
		}
	}
	handler := server.Handler()
	for _, path := range []string{"/accounts", "/sessions", "/accounts/confirm"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d", path, rec.Code)
		}
	}
	server.accounts.release()
	if !server.accounts.admit(t.Context()) {
		t.Fatal("released capacity was not reusable")
	}
}
