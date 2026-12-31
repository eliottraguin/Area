package ai

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	model "github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Reactions runs the model actions of one service with its provider.
type Reactions struct {
	Provider model.Provider
	// Key returns the API key of the user who owns the run. Nil when the
	// provider needs none.
	Key func(ctx context.Context, userID string) (string, error)
	// Cache serves repeated work of a user without a call, none when nil.
	// Service and Model tell apart the answers of different models.
	Cache          Cache
	Service, Model string
}

// Cache keeps the answers already given to each user.
type Cache interface {
	Get(ctx context.Context, userID string, key []byte) (string, bool, error)
	Put(ctx context.Context, userID string, key []byte, answer string) error
}

// generate asks the model, unless this user already got the answer. A failing
// cache only costs a call: it never fails the node.
func (c Reactions) generate(ctx context.Context, userID string, request model.Request) (string, error) {
	if c.Cache == nil {
		return c.Provider.Generate(ctx, request)
	}
	key := model.CacheKey(c.Service, c.Model, request.Instructions, request.Input)
	answer, found, err := c.Cache.Get(ctx, userID, key)
	if err != nil {
		slog.WarnContext(ctx, "model cache unavailable", "error", err)
	} else if found {
		return answer, nil
	}
	answer, err = c.Provider.Generate(ctx, request)
	if err != nil || strings.TrimSpace(answer) == "" {
		return answer, err
	}
	if err := c.Cache.Put(ctx, userID, key, answer); err != nil {
		slog.WarnContext(ctx, "answer not cached", "error", err)
	}
	return answer, nil
}

// Timeout implements engine.Slow: a model, above all a local one that has to
// be loaded first, often needs more than the default limit.
func (Reactions) Timeout() time.Duration { return 2 * time.Minute }

// Request is what a node sends to the model, false for an unknown action.
func Request(capability, text string) (model.Request, bool) {
	for _, t := range tasks {
		if t.id == capability {
			return model.Request{Task: t.id, Instructions: t.instructions, Input: text}, true
		}
	}
	return model.Request{}, false
}

// React implements engine.Connector.
func (c Reactions) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	for _, t := range tasks {
		if t.id != r.Capability {
			continue
		}
		text, _ := r.Parameters["text"].(string)
		if strings.TrimSpace(text) == "" {
			return nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Expected a non-empty text", Permanent: true}
		}
		request, _ := Request(t.id, text)
		if c.Key != nil {
			key, err := c.Key(ctx, r.UserID)
			if errors.Is(err, connections.ErrConnectionNotFound) || errors.Is(err, connections.ErrReconnectRequired) {
				return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Connect this service again", Permanent: true}
			}
			if err != nil {
				return nil, err
			}
			request.APIKey = key
		}
		answer, err := c.generate(ctx, r.UserID, request)
		var failure model.Failure
		if errors.As(err, &failure) {
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "No answer: " + string(failure), Permanent: failure.Permanent()}
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(answer) == "" {
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "The model returned no text"}
		}
		return map[string]any{t.output: answer}, nil
	}
	return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Unsupported model action", Permanent: true}
}
