package gmail

import (
	"context"
	"net/http"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

const APIHost = "gmail.googleapis.com"

// CheckMailbox verifies delegated access before accepting an already received
// event for execution. The event payload stays the one recorded by hooks.
func CheckMailbox(access oauthflow.Access) func(context.Context, string) error {
	return func(ctx context.Context, owner string) error {
		client, err := access.Authorize(ctx, owner)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://"+APIHost+"/gmail/v1/users/me/profile?fields=historyId", nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not verify mailbox access",
				Permanent: res.StatusCode < 500 && res.StatusCode != http.StatusTooManyRequests && res.StatusCode != http.StatusForbidden}
		}
		return nil
	}
}
