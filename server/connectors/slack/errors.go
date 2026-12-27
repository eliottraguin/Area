package slack

import (
	"context"
	"errors"
	"net/http"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
)

func permanent(code, message string) *engine.NodeError {
	return &engine.NodeError{Code: code, Message: message, Permanent: true}
}

func invalidPage() *engine.NodeError {
	return &engine.NodeError{Code: "invalid_slack_page", Message: "Could not read the Slack channel history"}
}

// Slack also reports token errors in HTTP 200 responses. Only act on the
// exact rejected token, since another worker may already have renewed it.
func grantFailure(reason string) *engine.NodeError {
	switch reason {
	case "token_expired":
		return &engine.NodeError{Code: "slack_token_expired", Message: "Slack access expired"}
	case "invalid_auth", "token_revoked", "account_inactive", "not_authed":
		return permanent("reconnect_required", "Reconnect Slack")
	default:
		return nil
	}
}

func handleGrant(ctx context.Context, access oauthflow.Access, owner, rejected string, failure *engine.NodeError) error {
	if rejected == "" {
		return failure
	}
	switch failure.Code {
	case "reconnect_required":
		if err := connections.RejectToken(ctx, access.Pool, access.Key, owner, access.Service, rejected); err != nil {
			return &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not update Slack connection"}
		}
		// A late rejection can refer to a token another worker has
		// already replaced. Check the current grant after the guarded update.
		current, err := connections.AccessToken(ctx, access.Pool, access.Key, owner, access.Service, access.Refresher)
		if err == nil && current.AccessToken != rejected {
			return &engine.NodeError{Code: oauthflow.CodeAccessRenewed, Message: "Slack access renewed. Retry the request"}
		}
		if err != nil && !errors.Is(err, connections.ErrReconnectRequired) && !errors.Is(err, connections.ErrConnectionNotFound) {
			return &engine.NodeError{Code: oauthflow.CodeAccessUnavailable, Message: "Could not check Slack access"}
		}
	case "slack_token_expired":
		_, err := connections.RefreshRejected(ctx, access.Pool, access.Key, owner, access.Service, rejected, access.Refresher)
		if errors.Is(err, connections.ErrReconnectRequired) || errors.Is(err, connections.ErrConnectionNotFound) {
			return permanent("reconnect_required", "Reconnect Slack")
		}
		if err != nil {
			return &engine.NodeError{Code: oauthflow.CodeAccessRefreshFailed, Message: "Could not renew Slack access"}
		}
		return &engine.NodeError{Code: oauthflow.CodeAccessRenewed, Message: "Slack access renewed. Retry the request"}
	}
	return failure
}

func (s channelSource) readError(ctx context.Context, owner, rejected string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var node *engine.NodeError
	if errors.As(err, &node) && node.Code != engine.CodeReactionFailed {
		return node
	}
	var rate *slackapi.RateLimitedError
	if errors.As(err, &rate) {
		if rate.RetryAfter <= 0 {
			return permanent("rate_limit_invalid", "Slack returned an invalid retry delay")
		}
		return &engine.NodeError{Code: "rate_limited", Message: "Slack rate limit reached", RetryAfter: rate.RetryAfter}
	}
	var refusal slackapi.SlackErrorResponse
	switch {
	case errors.As(err, &refusal):
		if failure := grantFailure(refusal.Err); failure != nil {
			return handleGrant(ctx, s.access, owner, rejected, failure)
		}
		switch refusal.Err {
		case "channel_not_found", "not_in_channel", "is_archived", "channel_is_limited_access":
			return channelUnavailable()
		case "missing_scope":
			return permanent("slack_missing_scope", "Reconnect Slack and allow public and private channel history")
		case "no_permission", "restricted_action", "access_denied", "ekm_access_denied", "not_allowed_token_type",
			"accesslimited", "enterprise_is_restricted", "team_access_not_granted", "two_factor_setup_required":
			return permissionDenied()
		case "invalid_ts_latest", "invalid_ts_oldest", "invalid_cursor":
			return invalidPage()
		case "ratelimited", "rate_limited":
			return &engine.NodeError{Code: "rate_limited", Message: "Slack rate limit reached", RetryAfter: time.Minute}
		}
	case errors.Is(err, errResponseTooLarge):
		return invalidPage()
	}
	if failure := statusFailure(err); failure != nil {
		return failure
	}
	// The provider error body and URL can contain private information.
	return &engine.NodeError{Code: "slack_unavailable", Message: "Could not read Slack messages. AREA will retry"}
}

func channelUnavailable() *engine.NodeError {
	return permanent("slack_channel_unavailable", "Check the Slack channel ID and the connected member's access")
}

func permissionDenied() *engine.NodeError {
	return permanent("insufficient_permissions", "Check Slack channel permissions and workspace restrictions")
}

func statusFailure(err error) *engine.NodeError {
	var status slackapi.StatusCodeError
	if errors.As(err, &status) {
		switch status.Code {
		case http.StatusForbidden:
			return permissionDenied()
		case http.StatusNotFound:
			return channelUnavailable()
		}
	}
	return nil
}

func writeFailure(err error) *engine.NodeError {
	if failure := statusFailure(err); failure != nil {
		return failure
	}
	var slackErr slackapi.SlackErrorResponse
	if errors.As(err, &slackErr) {
		if failure := grantFailure(slackErr.Err); failure != nil {
			return failure
		}
		switch slackErr.Err {
		case "channel_not_found", "not_in_channel", "is_archived":
			return permanent(engine.CodeReactionFailed, "Slack channel is unavailable or inaccessible")
		case "missing_scope", "no_permission", "restricted_action", "access_denied":
			return permanent(engine.CodeReactionFailed, "Slack permission is missing")
		case "invalid_blocks", "invalid_blocks_format", "msg_blocks_too_long", "msg_too_long", "no_text":
			return permanent(engine.CodeInvalidValue, "Slack rejected the message content or formatting")
		}
	}
	// Network errors, unrecognized provider errors, and malformed receipts may
	// follow an accepted write. Keep the reservation to prevent a duplicate.
	return uncertainMessage()
}
