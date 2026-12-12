// Package connectors lists the connectors compiled into the server. Each one
// lives in its own package; adding a service means adding it here.
package connectors

import (
	"fmt"

	"github.com/eliottraguin/area/server/connectors/github"
	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/connectors/slack"
	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/connections"
)

// Catalogue returns every connector, in the order clients list them.
func Catalogue() ([]catalog.Service, error) {
	services := []catalog.Service{gmail.Descriptor(), github.Descriptor(), slack.Descriptor()}
	return services, catalog.Validate(services)
}

// OAuthProviders loads the configured authorization flows for connectors.
func OAuthProviders(getenv func(string) string) (map[string]connections.OAuthProvider, error) {
	providers := make(map[string]connections.OAuthProvider)
	factories := []struct {
		serviceID string
		create    func(func(string) string) (connections.OAuthProvider, error)
	}{
		{serviceID: gmail.Descriptor().ID, create: gmail.OAuthProvider},
		{serviceID: github.Descriptor().ID, create: github.OAuthProvider},
	}
	for _, factory := range factories {
		provider, err := factory.create(getenv)
		if err != nil {
			return nil, fmt.Errorf("configure %s OAuth: %w", factory.serviceID, err)
		}
		if provider != nil {
			providers[factory.serviceID] = provider
		}
	}
	return providers, nil
}
