package gmail

import (
	"context"
	"errors"
	"net/http"

	"google.golang.org/api/googleapi"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

// checkMailboxAccess verifies the owner's Gmail grant when a recorded event
// starts a run. Polling for new messages is handled separately in poll.go.
func checkMailboxAccess(access oauthflow.Access) func(context.Context, string) error {
	return func(ctx context.Context, owner string) error {
		client, err := newClient(ctx, access, owner)
		if err != nil {
			return err
		}
		_, err = client.Users.GetProfile("me").Fields("historyId").Context(ctx).Do()
		if err == nil {
			return nil
		}
		var node *engine.NodeError
		if errors.As(err, &node) {
			return node
		}
		var response *googleapi.Error
		permanent := errors.As(err, &response) && response.Code < 500 && response.Code != http.StatusTooManyRequests && response.Code != http.StatusForbidden
		return &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not verify mailbox access", Permanent: permanent}
	}
}
