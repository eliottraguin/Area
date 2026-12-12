// Package registration defines the services supplied by compiled connectors.
package registration

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

type Connector struct {
	Descriptor func() catalog.Service
	OAuth      func(func(string) string) (connections.OAuthProvider, error)
	Workflow   func(*pgxpool.Pool, [32]byte, connections.OAuthProvider) Workflow
}

type Workflow struct {
	Reaction engine.Connector
	Trigger  func(context.Context, string) error
	Pollers  map[string]hooks.Poller
}
