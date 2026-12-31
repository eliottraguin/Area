// Package connectors lists the connectors compiled into the server. Each one
// lives in its own package; adding a service means adding it here.
package connectors

import (
	"fmt"

	"github.com/eliottraguin/area/server/connectors/ai"
	"github.com/eliottraguin/area/server/connectors/github"
	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/connectors/internal/registration"
	"github.com/eliottraguin/area/server/connectors/slack"
	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/connections"
)

// registry is the single list of connectors compiled into the server.
func registry() []registration.Connector {
	return []registration.Connector{gmail.Register(), github.Register(), slack.Register()}
}

// Catalogue returns every connector, in the order clients list them.
func Catalogue() ([]catalog.Service, error) {
	services := make([]catalog.Service, 0)
	for _, connector := range registry() {
		services = append(services, connector.Descriptor())
	}
	return services, catalog.Validate(services)
}

// EnabledCatalogue adds the services this instance turned on by configuration.
func EnabledCatalogue(getenv func(string) string) ([]catalog.Service, error) {
	services, err := Catalogue()
	if err != nil {
		return nil, err
	}
	models, err := ai.Enabled(getenv)
	if err != nil {
		return nil, err
	}
	services = append(services, models...)
	return services, catalog.Validate(services)
}

// KeyServices lists the services connected without consent, enabled or not: a
// user can always disconnect one the administrator turned off.
func KeyServices() []string {
	return ai.Services()
}

// OAuthProviders loads the configured authorization flows for connectors.
func OAuthProviders(getenv func(string) string) (map[string]connections.OAuthProvider, error) {
	providers := make(map[string]connections.OAuthProvider)
	for _, connector := range registry() {
		if connector.OAuth == nil {
			continue
		}
		provider, err := connector.OAuth(getenv)
		if err != nil {
			return nil, fmt.Errorf("configure %s OAuth: %w", connector.Descriptor().ID, err)
		}
		if provider != nil {
			providers[connector.Descriptor().ID] = provider
		}
	}
	return providers, nil
}
