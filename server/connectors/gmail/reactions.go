package gmail

import (
	"context"
	"strings"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Reactions sends new messages and replies with the workflow owner's grant.
type Reactions struct{ Access oauthflow.Access }

func (c Reactions) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	if r.Capability != "mail.send" && r.Capability != "mail.response" {
		return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Unsupported Gmail reaction", Permanent: true}
	}
	run, node, ok := strings.Cut(r.IdempotencyKey, ":")
	if !ok || run == "" || node == "" {
		return nil, invalidMail("Missing workflow step identifier")
	}
	body, _ := r.Parameters["body"].(string)
	if strings.TrimSpace(body) == "" {
		return nil, invalidMail("Expected a non-empty email body")
	}

	trace, err := (mailTrace{key: c.Access.Key, owner: r.UserID}).next(r.TriggerTrace)
	if err != nil {
		return nil, err
	}

	api, err := newClient(ctx, c.Access, r.UserID)
	if err != nil {
		return nil, err
	}
	var mail outgoingMail
	if r.Capability == "mail.response" {
		id, _ := r.Parameters["message_id"].(string)
		mail, err = responseMail(ctx, api, id)
	} else {
		mail, err = newMail(r.Parameters)
	}
	if err != nil {
		return nil, err
	}
	request, err := mail.message(body, trace)
	if err != nil {
		return nil, err
	}
	return c.deliver(ctx, api, run, node, request)
}

func invalidMail(message string) error {
	return &engine.NodeError{Code: engine.CodeInvalidValue, Message: message, Permanent: true}
}
