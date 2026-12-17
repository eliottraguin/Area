package gmail

import (
	"context"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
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
		return readFailure(err, "Could not verify mailbox access")
	}
}
