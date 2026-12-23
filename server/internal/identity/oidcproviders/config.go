package oidcproviders

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/eliottraguin/area/server/internal/identity"
)

//go:embed */provider.json
var definitions embed.FS

type metadata struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	Keys          string `json:"jwks_uri"`
	Prompt        string `json:"prompt"`
}

// Load reads trusted, compiled-in endpoints. Only credentials and deployment
// addresses come from the environment. An entirely unset provider is disabled.
func Load(getenv func(string) string, trustProxy bool) ([]identity.OIDCRegistration, error) {
	return load(definitions, getenv, trustProxy)
}

func load(files fs.FS, getenv func(string) string, trustProxy bool) ([]identity.OIDCRegistration, error) {
	names, err := fs.Glob(files, "*/provider.json")
	if err != nil {
		return nil, err
	}
	var providers []identity.OIDCRegistration
	for _, name := range names {
		id := path.Dir(name)
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		var m metadata
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, raw := range []string{m.Issuer, m.Authorization, m.Token, m.Keys} {
			if !strings.HasPrefix(raw, "https://") || !identity.ValidOIDCURL(raw, "") {
				return nil, fmt.Errorf("invalid HTTPS endpoint in %s", name)
			}
		}
		prefix := "AREA_OIDC_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
		clientID := getenv(prefix + "CLIENT_ID")
		secret := getenv(prefix + "CLIENT_SECRET")
		callback := getenv(prefix + "REDIRECT_URL")
		if clientID == "" && secret == "" && callback == "" {
			continue
		}
		if strings.TrimSpace(clientID) == "" || strings.TrimSpace(secret) == "" {
			return nil, fmt.Errorf("missing client ID or secret for %s OIDC", id)
		}
		route := "/oidc/" + id + "/callback"
		if trustProxy {
			route = "/api" + route
		}
		if !identity.ValidOIDCURL(callback, route) {
			return nil, fmt.Errorf("invalid %sREDIRECT_URL", prefix)
		}
		providers = append(providers, identity.OIDCRegistration{ID: id, Provider: newProvider(m, clientID, secret, callback), Callback: callback})
	}
	return providers, nil
}
