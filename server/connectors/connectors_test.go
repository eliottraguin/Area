package connectors_test

import (
	"encoding/base64"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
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
}
