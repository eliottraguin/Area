package slack

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
)

const maxMessageCharacters = 4000

var channelID = regexp.MustCompile(`^[CG][A-Z0-9]+$`)

func (c Reactions) post(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	channel, message, err := messageParameters(r.Parameters)
	if err != nil {
		return nil, err
	}
	run, node, ok := strings.Cut(r.IdempotencyKey, ":")
	if !ok || run == "" || node == "" {
		return nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Missing workflow step identifier", Permanent: true}
	}
	api, err := newClient(ctx, c.Access, r.UserID)
	if err != nil {
		return nil, err
	}
	attempts := messageAttempts{pool: c.Access.Pool}
	output, err := sendReaction(ctx, attempts, api, run, node, channel, message)
	var failure *engine.NodeError
	if !errors.As(err, &failure) {
		return output, err
	}
	rejected := api.transport.rejectedToken()
	if rejected == "" {
		return output, err
	}
	switch failure.Code {
	case "reconnect_required":
		if err := connections.RejectToken(ctx, c.Access.Pool, c.Access.Key, r.UserID, c.Access.Service, rejected); err != nil {
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not update Slack connection"}
		}
	case "slack_token_expired":
		_, refreshErr := connections.RefreshRejected(ctx, c.Access.Pool, c.Access.Key, r.UserID, c.Access.Service, rejected, c.Access.Refresher)
		if releaseErr := attempts.release(ctx, run, node); releaseErr != nil {
			return nil, releaseErr
		}
		if errors.Is(refreshErr, connections.ErrReconnectRequired) || errors.Is(refreshErr, connections.ErrConnectionNotFound) {
			return nil, &engine.NodeError{Code: "reconnect_required", Message: "Reconnect Slack", Permanent: true}
		}
		if refreshErr != nil {
			return nil, &engine.NodeError{Code: oauthflow.CodeAccessRefreshFailed, Message: "Could not renew Slack access"}
		}
		return nil, &engine.NodeError{Code: oauthflow.CodeAccessRenewed, Message: "Slack access renewed; retry the request"}
	}
	return output, err
}

type reactionAttempts interface {
	reserve(context.Context, string, string) error
	release(context.Context, string, string) error
	rateLimited(context.Context, string, string, time.Duration) error
}

func sendReaction(ctx context.Context, attempts reactionAttempts, client messagePoster, run, node, channel, message string) (map[string]any, error) {
	if err := attempts.reserve(ctx, run, node); err != nil {
		return nil, err
	}
	output, err := postMessage(ctx, client, channel, message)
	if err == nil {
		return output, nil
	}
	var rate *slackapi.RateLimitedError
	if errors.As(err, &rate) {
		return nil, attempts.rateLimited(ctx, run, node, rate.RetryAfter)
	}
	var failure *engine.NodeError
	if errors.As(err, &failure) && (failure.Code == oauthflow.CodeAccessRenewed ||
		failure.Code == oauthflow.CodeAccessRefreshFailed || failure.Code == oauthflow.CodeAccessUnavailable) {
		if dbErr := attempts.release(ctx, run, node); dbErr != nil {
			return nil, dbErr
		}
		return nil, failure
	}
	var slackErr slackapi.SlackErrorResponse
	if errors.As(err, &slackErr) {
		switch slackErr.Err {
		case "token_expired":
			return nil, &engine.NodeError{Code: "slack_token_expired", Message: "Slack access expired"}
		case "invalid_auth", "token_revoked", "account_inactive":
			return nil, &engine.NodeError{Code: "reconnect_required", Message: "Reconnect Slack", Permanent: true}
		case "channel_not_found", "not_in_channel", "is_archived":
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Slack channel is unavailable or inaccessible", Permanent: true}
		case "missing_scope", "no_permission", "restricted_action":
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Slack permission is missing", Permanent: true}
		}
	}
	// Network errors, unrecognized provider errors, and malformed receipts may
	// follow an accepted write. Keep the reservation to prevent a duplicate.
	return nil, uncertainMessage()
}

type messagePoster interface {
	PostMessageContext(context.Context, string, ...slackapi.MsgOption) (string, string, error)
}

// messageParameters validates resolved workflow values before reserving a write.
func messageParameters(parameters map[string]any) (string, string, error) {
	channel, _ := parameters["channel"].(string)
	message, _ := parameters["message"].(string)
	if !channelID.MatchString(channel) || strings.TrimSpace(message) == "" ||
		!utf8.ValidString(message) || utf8.RuneCountInString(message) > maxMessageCharacters {
		return "", "", &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Expected a Slack channel ID and a message of at most 4000 characters", Permanent: true}
	}
	return channel, message, nil
}

// postMessage sends one request; the caller must reserve the effect beforehand
// and classify the outcome without blindly retrying a possibly accepted write.
func postMessage(ctx context.Context, client messagePoster, channel, message string) (map[string]any, error) {
	actualChannel, timestamp, err := client.PostMessageContext(ctx, channel,
		slackapi.MsgOptionText(message, false), slackapi.MsgOptionBlocks(notificationBlocks(message)...))
	if err != nil {
		return nil, err
	}
	if actualChannel == "" || timestamp == "" {
		return nil, &engine.NodeError{Code: "message_outcome_unknown", Message: "Check the Slack channel before repeating this message", Permanent: true}
	}
	return map[string]any{"channel": actualChannel, "message_id": timestamp}, nil
}
