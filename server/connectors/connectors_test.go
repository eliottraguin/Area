package connectors_test

import (
	"encoding/base64"
	"net/url"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func TestOAuthProviders(t *testing.T) {
	values := map[string]string{}
	getenv := func(key string) string { return values[key] }
	providers, err := connectors.OAuthProviders(getenv)
	if err != nil || len(providers) != 0 {
		t.Fatalf("unconfigured providers = %d, error = %v", len(providers), err)
	}
	values["AREA_GOOGLE_CLIENT_ID"] = "client"
	if _, err := connectors.OAuthProviders(getenv); err == nil {
		t.Fatal("expected incomplete configuration to fail")
	}
	values["AREA_GOOGLE_CLIENT_SECRET"] = "test-secret"
	values["AREA_OAUTH_STATE_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 32))
	values["AREA_GOOGLE_REDIRECT_URL"] = "http://localhost/callback"
	values["AREA_OAUTH_RETURN_URL"] = "http://localhost/services"
	providers, err = connectors.OAuthProviders(getenv)
	if err != nil || len(providers) != 1 || providers["gmail"] == nil {
		t.Fatalf("configured providers = %v, error = %v", providers, err)
	}
	if got := providers["gmail"].ReturnURL(); got != values["AREA_OAUTH_RETURN_URL"] {
		t.Fatalf("return URL = %q", got)
	}
	values["AREA_GITHUB_CLIENT_ID"] = "github-client"
	if _, err := connectors.OAuthProviders(getenv); err == nil {
		t.Fatal("expected incomplete GitHub configuration to fail")
	}
	values["AREA_GITHUB_CLIENT_SECRET"] = "test-github-secret"
	values["AREA_GITHUB_REDIRECT_URL"] = "http://localhost/api/oauth/github/callback"
	providers, err = connectors.OAuthProviders(getenv)
	if err != nil || len(providers) != 2 || providers["gmail"] == nil || providers["github"] == nil {
		t.Fatalf("expected Gmail and GitHub, got %d providers, error = %v", len(providers), err)
	}
	challenge := func(service string) string {
		t.Helper()
		u, err := url.Parse(providers[service].AuthorizationURL("same-state"))
		if err != nil || u.Query().Get("code_challenge") == "" {
			t.Fatalf("missing PKCE challenge for %s", service)
		}
		return u.Query().Get("code_challenge")
	}
	if challenge("gmail") == challenge("github") {
		t.Fatal("PKCE verifier must be bound to the service")
	}
}

func TestWorkflowRegistration(t *testing.T) {
	values := map[string]string{
		"AREA_OAUTH_STATE_KEY":  base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_OAUTH_TOKEN_KEY":  base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_OAUTH_RETURN_URL": "http://localhost/services",
	}
	getenv := func(key string) string { return values[key] }
	check := func(githubEnabled bool) {
		t.Helper()
		cfg, err := connectors.WorkflowConfig(nil, getenv)
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Services) != 3 || cfg.Triggers["gmail"] == nil {
			t.Fatal("catalogue or Gmail trigger missing")
		}
		reactions := cfg.Connector.(engine.Connectors)
		if (reactions["github"] != nil) != githubEnabled || reactions["slack"] != nil {
			t.Fatal("unexpected registered reactions")
		}
	}
	check(false)
	values["AREA_GITHUB_CLIENT_ID"] = "client"
	values["AREA_GITHUB_CLIENT_SECRET"] = "secret"
	values["AREA_GITHUB_REDIRECT_URL"] = "http://localhost/callback"
	check(true)
}

func TestSlackWorkflowRegistration(t *testing.T) {
	values := map[string]string{
		"AREA_OAUTH_STATE_KEY":     base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_OAUTH_TOKEN_KEY":     base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_OAUTH_RETURN_URL":    "http://localhost/services",
		"AREA_SLACK_CLIENT_SECRET": "test-secret",
		"AREA_SLACK_REDIRECT_URL":  "http://localhost/api/oauth/slack/callback",
	}
	for _, enabled := range []bool{false, true} {
		if enabled {
			values["AREA_SLACK_CLIENT_ID"] = "client"
		}
		cfg, err := connectors.WorkflowConfig(nil, func(k string) string { return values[k] })
		if err != nil {
			t.Fatal(err)
		}
		poll := cfg.Pollers[hooks.Source{Service: "slack", Capability: "message.posted"}]
		if (poll != nil) != enabled || (cfg.Connector.(engine.Connectors)["slack"] != nil) != enabled {
			t.Fatal("Slack trigger and reaction must follow OAuth configuration")
		}
	}
}
