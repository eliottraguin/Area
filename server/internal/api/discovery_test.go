package api_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestAboutReportsTheCallerAndTheTime(t *testing.T) {
	srv := api.NewServer(health.NewChecker(), slog.New(slog.DiscardHandler))
	for _, tc := range []struct{ name, remote, forwarded, want string }{
		{name: "direct", remote: "192.0.2.10:51234", want: "192.0.2.10"},
		{name: "direct over IPv6", remote: "[2001:db8::1]:51234", want: "2001:db8::1"},
		{name: "behind a proxy", remote: "172.18.0.2:40000", forwarded: "203.0.113.7", want: "203.0.113.7"},
		{name: "last entry wins", remote: "172.18.0.2:40000", forwarded: "198.51.100.1, 203.0.113.7", want: "203.0.113.7"},
		{name: "unreadable header", remote: "192.0.2.10:51234", forwarded: "not-an-ip", want: "192.0.2.10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/about.json", nil)
			req.RemoteAddr = tc.remote
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			rec := httptest.NewRecorder()
			before := time.Now().Unix()
			srv.Handler().ServeHTTP(rec, req)

			var about api.About
			if err := json.Unmarshal(rec.Body.Bytes(), &about); err != nil {
				t.Fatalf("decode: %v (body %s)", err, rec.Body)
			}
			if about.Client.Host != tc.want {
				t.Fatalf("client host = %q, want %q", about.Client.Host, tc.want)
			}
			if now := about.Server.CurrentTime; now < before || now > time.Now().Unix() {
				t.Fatalf("current time = %d, want the time of the request", now)
			}
		})
	}
}
