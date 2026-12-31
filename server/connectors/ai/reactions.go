package ai

import (
	"context"
	"strings"

	model "github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Reactions runs the model actions of one service with its provider.
type Reactions struct {
	Provider model.Provider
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
		answer, err := c.Provider.Generate(ctx, model.Request{Task: t.id, Instructions: t.instructions, Input: text})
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
