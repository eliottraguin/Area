// Package connectors lists the connectors compiled into the server. Each one
// lives in its own package; adding a service means adding it here.
package connectors

import (
	"github.com/eliottraguin/area/server/connectors/github"
	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/connectors/slack"
	"github.com/eliottraguin/area/server/internal/catalog"
)

// Catalogue returns every connector, in the order clients list them.
func Catalogue() ([]catalog.Service, error) {
	services := []catalog.Service{gmail.Descriptor(), github.Descriptor(), slack.Descriptor()}
	return services, catalog.Validate(services)
}
