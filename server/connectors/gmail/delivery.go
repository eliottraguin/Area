package gmail

import (
	"context"

	gmailapi "google.golang.org/api/gmail/v1"

	"github.com/eliottraguin/area/server/connectors/internal/effects"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Reserve only once all reads and validation have succeeded. Gmail does not
// support idempotency keys, so keep the reservation across a lost response or
// a crash between sending and writing the engine checkpoint.
func (c Reactions) deliver(ctx context.Context, api *gmailapi.Service, run, node string, request *gmailapi.Message) (map[string]any, error) {
	attempts := effects.New(c.Access.Pool, "gmail_message_attempts", "gmail_rate_limit_windows")
	if err := attempts.Reserve(ctx, run, node); err != nil {
		return nil, reservationError(err)
	}
	message, err := api.Users.Messages.Send("me", request).Context(ctx).Do()
	if err != nil {
		return nil, sendFailure(ctx, attempts, run, node, err)
	}
	if message == nil || message.Id == "" {
		return nil, unknownDelivery()
	}
	output := map[string]any{"message_id": message.Id}
	if request.ThreadId != "" {
		if message.ThreadId != request.ThreadId {
			return nil, &engine.NodeError{Code: "gmail_thread_unconfirmed", Message: "Gmail accepted the reply but did not confirm the original thread. Check Sent before repeating it.", Permanent: true}
		}
		output["thread_id"] = message.ThreadId
	}
	return output, nil
}
