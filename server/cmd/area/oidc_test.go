package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func TestOIDCConfiguration(t *testing.T) {
	env := map[string]string{}
	get := func(key string) string { return env[key] }
	if service, err := configuredOIDC(nil, get); err != nil || service != nil {
		t.Fatal("OIDC enabled by default")
	}
	env["AREA_OIDC_GOOGLE_CLIENT_ID"] = "client"
	env["AREA_OIDC_GOOGLE_CLIENT_SECRET"] = "secret"
	env["AREA_OIDC_GOOGLE_REDIRECT_URL"] = "https://area.example/api/oidc/google/callback"
	env["AREA_TRUST_PROXY_HEADERS"] = "true"
	env["AREA_OIDC_WEB_RETURN_URL"] = "https://area.example/auth/callback"
	env["AREA_OIDC_NATIVE_RETURN_URL"] = "area://oauth/callback"
	env["AREA_OIDC_STATE_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 32))
	if service, err := configuredOIDC(nil, get); err != nil || service == nil {
		t.Fatalf("valid configuration: %v", err)
	}
	for key, original := range env {
		env[key] = ""
		if _, err := configuredOIDC(nil, get); err == nil {
			t.Errorf("accepted missing %s", key)
		}
		env[key] = original
	}
	for _, raw := range []string{"http://example.org", "https://user@area.example", "https://area.example?next=evil", "https://area.example/#x", "javascript:bad"} {
		if identity.ValidOIDCURL(raw, "") {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestOIDCDiscoveryProbe(t *testing.T) {
	var hits atomic.Int32
	discovery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/.well-known/openid-configuration" {
			t.Error("wrong discovery endpoint")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"https://accounts.google.com"}`))
	}))
	target := discovery.URL + "/.well-known/openid-configuration"
	check := oidcHealth("example", target)
	defer discovery.Close()
	if err := check.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := check.Run(t.Context()); err != nil || hits.Load() != 1 {
		t.Fatal("discovery response not cached")
	}
	discovery.Close()
	results, ok := health.NewChecker(oidcHealth("example", target)).Run(t.Context())
	if !ok || results[0].Err == nil || results[0].Name != "provider:example-oidc" {
		t.Fatal("Provider outage must fail only the optional check")
	}
}
