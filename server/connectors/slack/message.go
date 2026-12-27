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
	// A refused Slack write is safe to retry if another worker has
	// already replaced the rejected credential.
	if failure.Code == "slack_token_expired" || (failure.Code == "reconnect_required" && api.transport.rejectedToken() != "") {
		if err := attempts.release(ctx, run, node); err != nil {
			return nil, err
		}
	}
	return nil, handleGrant(ctx, c.Access, r.UserID, api.transport.rejectedToken(), failure)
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
	if errors.As(err, &failure) {
		switch failure.Code {
		case "reconnect_required":
			// A refused HTTP request can invalidate the grant in the
			// authorized transport before the SDK gets a Slack response.
			return nil, failure
		case oauthflow.CodeAccessRenewed, oauthflow.CodeAccessRefreshFailed, oauthflow.CodeAccessUnavailable:
			if dbErr := attempts.release(ctx, run, node); dbErr != nil {
				return nil, dbErr
			}
			return nil, failure
		}
	}
	return nil, writeFailure(err)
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
		return nil, uncertainMessage()
	}
	return map[string]any{"channel": actualChannel, "message_id": timestamp}, nil
}
