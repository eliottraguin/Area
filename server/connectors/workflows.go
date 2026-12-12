package connectors

import (
	"context"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
)

// OAuthConfig loads the same providers and encryption key in both roles.
func OAuthConfig(getenv func(string) string) (map[string]connections.OAuthProvider, [32]byte, error) {
	providers, err := OAuthProviders(getenv)
	if err != nil || len(providers) == 0 {
		return providers, [32]byte{}, err
	}
	raw, err := base64.StdEncoding.DecodeString(getenv("AREA_OAUTH_TOKEN_KEY"))
	if err != nil || len(raw) != 32 {
		return nil, [32]byte{}, errors.New("AREA_OAUTH_TOKEN_KEY must be 32 bytes encoded in base64")
	}
	return providers, [32]byte(raw), nil
}

// WorkflowConfig binds each connector to its own grants. Only the worker
// resolves the owner's credentials, after loading a job's run ID.
func WorkflowConfig(pool *pgxpool.Pool, getenv func(string) string) (engine.Config, error) {
	services, err := Catalogue()
	if err != nil {
		return engine.Config{}, err
	}
	providers, key, err := OAuthConfig(getenv)
	if err != nil {
		return engine.Config{}, err
	}
	reactions := engine.Connectors{}
	triggers := map[string]func(context.Context, string) error{}
	for _, connector := range registry() {
		if connector.Workflow == nil {
			continue
		}
		id := connector.Descriptor().ID
		workflow := connector.Workflow(pool, key, providers[id])
		if workflow.Reaction != nil {
			reactions[id] = workflow.Reaction
		}
		if workflow.Trigger != nil {
			triggers[id] = workflow.Trigger
		}
	}
	return engine.Config{Services: services, Connector: reactions, Triggers: triggers}, nil
}
