// Package connectors lists the connectors compiled into the server. Each one
// lives in its own package; adding a service means adding it here.
package connectors

import (
	"github.com/eliottraguin/area/server/connectors/github"
	"github.com/eliottraguin/area/server/connectors/gmail"
	"github.com/eliottraguin/area/server/connectors/slack"
	"github.com/eliottraguin/area/server/internal/catalog"
)

// Catalogue registers every connector.
func Catalogue() (*catalog.Registry, error) {
	return catalog.New(gmail.Descriptor(), github.Descriptor(), slack.Descriptor())
}
