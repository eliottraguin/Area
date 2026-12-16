package googleoidc

import (
	"errors"
	"strings"

	"github.com/eliottraguin/area/server/internal/identity"
)

// Config holds the Google-specific OIDC settings.
type Config struct{ ClientID, Secret, Callback string }

func LoadConfig(getenv func(string) string) Config {
	return Config{getenv("AREA_OIDC_GOOGLE_CLIENT_ID"), getenv("AREA_OIDC_GOOGLE_CLIENT_SECRET"), getenv("AREA_OIDC_GOOGLE_REDIRECT_URL")}
}

func (c Config) Empty() bool { return c.ClientID == "" && c.Secret == "" && c.Callback == "" }

func (c Config) Validate(trustProxy bool) error {
	if strings.TrimSpace(c.ClientID) == "" || strings.TrimSpace(c.Secret) == "" {
		return errors.New("missing client ID or secret for Google OIDC")
	}
	path := "/oidc/google/callback"
	if trustProxy {
		path = "/api" + path
	}
	if !identity.ValidOIDCURL(c.Callback, path) {
		return errors.New("invalid AREA_OIDC_GOOGLE_REDIRECT_URL")
	}
	return nil
}
