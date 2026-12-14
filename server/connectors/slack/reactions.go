package slack

import (
	"context"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Reactions provides Slack workflow reactions.
type Reactions struct{ Access oauthflow.Access }

func (c Reactions) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	switch r.Capability {
	case "message.post":
		return c.post(ctx, r)
	default:
		return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Unsupported Slack reaction", Permanent: true}
	}
}
