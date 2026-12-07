package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/api"
)

func TestAboutReportsTheCallerAndTheTime(t *testing.T) {
	srv := newServer(t)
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

// The two descriptions come from the same registry: about.json names each
// service and capability by the identifier that GET /services gives.
func TestAboutAndServicesListTheSameIdentifiers(t *testing.T) {
	srv := newServer(t)
	get := func(path string, into any) {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("decode %s: %v (body %s)", path, err, rec.Body)
		}
	}
	var about api.About
	var catalogue api.ServiceCatalogue
	get("/about.json", &about)
	get("/services", &catalogue)

	var fromAbout, fromServices []string
	for _, s := range about.Server.Services {
		for _, c := range s.Actions {
			fromAbout = append(fromAbout, s.Name+" action "+c.Name)
		}
		for _, c := range s.Reactions {
			fromAbout = append(fromAbout, s.Name+" reaction "+c.Name)
		}
	}
	for _, s := range catalogue.Services {
		for _, c := range s.Actions {
			fromServices = append(fromServices, s.Id+" action "+c.Id)
		}
		for _, c := range s.Reactions {
			fromServices = append(fromServices, s.Id+" reaction "+c.Id)
		}
	}
	want := []string{
		"gmail action message.received",
		"github action issue.opened",
		"github reaction issue.create",
		"github reaction issue.comment",
		"slack action message.posted",
		"slack reaction message.post",
	}
	if !slices.Equal(fromServices, want) || !slices.Equal(fromAbout, want) {
		t.Fatalf("services = %q\nabout = %q\nwant %q", fromServices, fromAbout, want)
	}
}
