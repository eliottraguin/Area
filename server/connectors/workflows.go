package connectors

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors/ai"
	model "github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

// OAuthConfig loads the same providers and encryption key in both roles.
func OAuthConfig(getenv func(string) string) (map[string]connections.OAuthProvider, [32]byte, error) {
	providers, err := OAuthProviders(getenv)
	if err != nil {
		return nil, [32]byte{}, err
	}
	models, err := ai.Enabled(getenv)
	if err != nil {
		return nil, [32]byte{}, err
	}
	if len(providers) == 0 && len(models) == 0 {
		return providers, [32]byte{}, nil
	}
	raw, err := base64.StdEncoding.DecodeString(getenv("AREA_OAUTH_TOKEN_KEY"))
	if err != nil || len(raw) != 32 {
		return nil, [32]byte{}, errors.New("AREA_OAUTH_TOKEN_KEY must be 32 bytes encoded in base64")
	}
	return providers, [32]byte(raw), nil
}

type Runtime struct {
	engine.Config
	Pollers        hooks.Pollers
	OAuthProviders map[string]connections.OAuthProvider
	OAuthTokenKey  [32]byte
	// ModelPreview gives what a model node would send, without sending it.
	ModelPreview func(serviceID, capability, text string) (string, model.Request, bool)
}

// WorkflowConfig binds each connector to its own grants. Only the worker
// resolves the owner's credentials, after loading a job's run ID.
func WorkflowConfig(pool *pgxpool.Pool, getenv func(string) string) (Runtime, error) {
	services, err := EnabledCatalogue(getenv)
	if err != nil {
		return Runtime{}, err
	}
	providers, key, err := OAuthConfig(getenv)
	if err != nil {
		return Runtime{}, err
	}
	reactions := engine.Connectors{}
	pollers := hooks.Pollers{}
	triggers := map[string]func(context.Context, string) error{}
	for _, connector := range registry() {
		if connector.Workflow == nil {
			continue
		}
		id := connector.Descriptor().ID
		workflow := connector.Workflow(pool, key, providers[id])
		for capability, poll := range workflow.Pollers {
			pollers[hooks.Source{Service: id, Capability: capability}] = poll
		}
		if workflow.Reaction != nil {
			reactions[id] = workflow.Reaction
		}
		if workflow.Trigger != nil {
			triggers[id] = workflow.Trigger
		}
	}
	if err := registerModels(reactions, pool, key, getenv); err != nil {
		return Runtime{}, err
	}
	return Runtime{
		Config:  engine.Config{Services: services, Connector: reactions, Triggers: triggers},
		Pollers: pollers, OAuthProviders: providers, OAuthTokenKey: key,
		ModelPreview: modelPreview(reactions),
	}, nil
}

func modelPreview(reactions engine.Connectors) func(string, string, string) (string, model.Request, bool) {
	return func(serviceID, capability, text string) (string, model.Request, bool) {
		connector, ok := reactions[serviceID].(ai.Reactions)
		if !ok {
			return "", model.Request{}, false
		}
		request, ok := ai.Request(capability, text)
		return connector.Model, request, ok
	}
}

// registerModels binds each enabled provider to its adapter, or to the offline
// one when AREA_AI_OFFLINE is set.
func registerModels(reactions engine.Connectors, pool *pgxpool.Pool, key [32]byte, getenv func(string) string) error {
	offline := false
	if raw := getenv("AREA_AI_OFFLINE"); raw != "" {
		var err error
		if offline, err = strconv.ParseBool(raw); err != nil {
			return fmt.Errorf("AREA_AI_OFFLINE: expected true or false, got %q", raw)
		}
	}
	models, err := ai.Enabled(getenv)
	if err != nil {
		return err
	}
	for _, service := range models {
		// An offline answer is never served once the real model is used.
		connector := ai.Reactions{Provider: model.Deterministic{}, Service: service.ID, Model: "offline"}
		if !offline {
			var err error
			if connector.Provider, connector.Model, err = modelProvider(service.ID, getenv); err != nil {
				return err
			}
		}
		// Only the configuration checks run without a database.
		if pool != nil {
			connector.Cache = model.Cache{Pool: pool}
		}
		if !offline && service.Connection == catalog.ConnectionAPIKey {
			connector.Key = func(ctx context.Context, userID string) (string, error) {
				token, err := connections.AccessToken(ctx, pool, key, userID, service.ID, nil)
				if err != nil {
					return "", err
				}
				return token.AccessToken, nil
			}
		}
		reactions[service.ID] = connector
	}
	return nil
}

// modelProvider reads what the administrator chose: users never give an
// address nor a model.
func modelProvider(id string, getenv func(string) string) (model.Provider, string, error) {
	required := func(name string) (string, error) {
		value := getenv(name)
		if value == "" {
			return "", fmt.Errorf("%s is required when AREA_AI_PROVIDERS contains %s", name, id)
		}
		return value, nil
	}
	if id == "claude" {
		name := getenv("AREA_AI_CLAUDE_MODEL")
		if name == "" {
			name = model.DefaultClaudeModel
		}
		return model.Claude{Model: name}, name, nil
	}
	name, err := required("AREA_AI_" + strings.ToUpper(id) + "_MODEL")
	if err != nil {
		return nil, "", err
	}
	switch id {
	case "openai":
		return model.Compatible{BaseURL: "https://api.openai.com/v1", Model: name}, name, nil
	case "gemini":
		return model.Compatible{BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: name}, name, nil
	case "ollama":
		raw, err := required("AREA_AI_OLLAMA_URL")
		if err != nil {
			return nil, "", err
		}
		address, err := url.Parse(raw)
		if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
			return nil, "", errors.New("AREA_AI_OLLAMA_URL: expected an http or https address")
		}
		return model.Compatible{BaseURL: strings.TrimSuffix(raw, "/") + "/v1", Model: name}, name, nil
	default:
		return nil, "", fmt.Errorf("no adapter for provider %q", id)
	}
}
