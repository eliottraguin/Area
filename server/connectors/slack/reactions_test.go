package slack

import (
	"context"
	"errors"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

type fakeAttempts struct {
	reserved, released, rateLimitCalls int
	releaseErr                         error
}

func (a *fakeAttempts) reserve(context.Context, string, string) error { a.reserved++; return nil }
func (a *fakeAttempts) release(context.Context, string, string) error {
	a.released++
	return a.releaseErr
}
func (a *fakeAttempts) rateLimited(_ context.Context, _, _ string, delay time.Duration) error {
	a.rateLimitCalls++
	return &engine.NodeError{Code: "rate_limited", RetryAfter: delay}
}

type fakePoster struct{ err error }

func (p fakePoster) PostMessageContext(context.Context, string, ...slackapi.MsgOption) (string, string, error) {
	return "C123", "123.456", p.err
}

func TestSendReactionOutcomes(t *testing.T) {
	tests := []struct {
		name, code     string
		err            error
		rate, released int
	}{
		{name: "success"},
		{name: "rate limit", code: "rate_limited", err: &slackapi.RateLimitedError{RetryAfter: time.Second}, rate: 1},
		{name: "inaccessible", code: engine.CodeReactionFailed, err: slackapi.SlackErrorResponse{Err: "not_in_channel"}},
		{name: "revoked", code: "reconnect_required", err: slackapi.SlackErrorResponse{Err: "token_revoked"}},
		{name: "rejected before SDK", code: "reconnect_required", err: permanent("reconnect_required", "Reconnect Slack")},
		{name: "refreshed", code: oauthflow.CodeAccessRenewed, err: &engine.NodeError{Code: oauthflow.CodeAccessRenewed}, released: 1},
		{name: "refresh failed", code: oauthflow.CodeAccessRefreshFailed, err: &engine.NodeError{Code: oauthflow.CodeAccessRefreshFailed}, released: 1},
		{name: "access unavailable", code: oauthflow.CodeAccessUnavailable, err: &engine.NodeError{Code: oauthflow.CodeAccessUnavailable}, released: 1},
		{name: "forbidden", code: "insufficient_permissions", err: slackapi.StatusCodeError{Code: 403}},
		{name: "missing channel", code: "slack_channel_unavailable", err: slackapi.StatusCodeError{Code: 404}},
		{name: "server error", code: "message_outcome_unknown", err: slackapi.StatusCodeError{Code: 503}},
		{name: "scope", code: engine.CodeReactionFailed, err: slackapi.SlackErrorResponse{Err: "missing_scope"}},
		{name: "invalid blocks", code: engine.CodeInvalidValue, err: slackapi.SlackErrorResponse{Err: "invalid_blocks"}},
		{name: "long blocks", code: engine.CodeInvalidValue, err: slackapi.SlackErrorResponse{Err: "msg_blocks_too_long"}},
		{name: "unknown provider response", code: "message_outcome_unknown", err: slackapi.SlackErrorResponse{Err: "fatal_error"}},
		{name: "lost response", code: "message_outcome_unknown", err: context.DeadlineExceeded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			attempts := &fakeAttempts{}
			out, err := sendReaction(t.Context(), attempts, fakePoster{err: tc.err}, "run", "node", "C123", "test")
			if tc.code == "" {
				if err != nil || out["message_id"] != "123.456" {
					t.Fatalf("success: %v", err)
				}
			} else {
				var failure *engine.NodeError
				if !errors.As(err, &failure) || failure.Code != tc.code {
					t.Fatalf("unexpected result: %v", err)
				}
			}
			if attempts.reserved != 1 || attempts.rateLimitCalls != tc.rate || attempts.released != tc.released {
				t.Fatalf("incorrect reservation handling: %+v", attempts)
			}
		})
	}
}

func TestReleaseFailureStopsRetry(t *testing.T) {
	attempts := &fakeAttempts{releaseErr: errors.New("release failed")}
	client := fakePoster{err: &engine.NodeError{Code: oauthflow.CodeAccessRenewed}}
	_, err := sendReaction(t.Context(), attempts, client, "run", "node", "C123", "test")
	if !errors.Is(err, attempts.releaseErr) || attempts.released != 1 {
		t.Fatal("lost release failure")
	}
}

func TestRejectInvalidReactionBeforePosting(t *testing.T) {
	valid := map[string]any{"channel": "C123", "message": "report"}
	for _, tc := range []struct {
		capability, key, code string
		params                map[string]any
	}{
		{"message.posted", "run:node", engine.CodeReactionUnavailable, valid},
		{"message.post", "run:node", engine.CodeInvalidValue, nil},
		{"message.post", "run", engine.CodeInvalidValue, valid},
		{"message.post", ":node", engine.CodeInvalidValue, valid},
		{"message.post", "run:", engine.CodeInvalidValue, valid},
		{"message.post", "run:node", engine.CodeReactionUnavailable, valid},
	} {
		_, err := (Reactions{}).React(t.Context(), engine.Reaction{
			Capability: tc.capability, IdempotencyKey: tc.key, Parameters: tc.params,
		})
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != tc.code || !failure.Permanent {
			t.Fatalf("invalid input to %s: %v", tc.capability, err)
		}
	}
}
