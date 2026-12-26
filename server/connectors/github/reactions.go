package github

import (
	"context"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

type Reactions struct {
	Access oauthflow.Access
}

func (c Reactions) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	switch r.Capability {
	case "issue.comment":
		return c.comment(ctx, r)
	case "issue.create":
		return c.createIssue(ctx, r)
	default:
		return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Unsupported GitHub reaction", Permanent: true}
	}
}
