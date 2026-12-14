package slack

import (
	"context"
	"errors"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/internal/engine"
)

type fakeAttempts struct {
	reserved, released, rateLimitCalls int
}

func (a *fakeAttempts) reserve(context.Context, string, string) error { a.reserved++; return nil }
func (a *fakeAttempts) release(context.Context, string, string) error { a.released++; return nil }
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
		name, code string
		err        error
		rate       int
	}{
		{name: "success"},
		{name: "rate limit", code: "rate_limited", err: &slackapi.RateLimitedError{RetryAfter: time.Second}, rate: 1},
		{name: "inaccessible", code: engine.CodeReactionFailed, err: slackapi.SlackErrorResponse{Err: "not_in_channel"}},
		{name: "revoked", code: "reconnect_required", err: slackapi.SlackErrorResponse{Err: "token_revoked"}},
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
			if attempts.reserved != 1 || attempts.rateLimitCalls != tc.rate || attempts.released != 0 {
				t.Fatalf("incorrect reservation handling: %+v", attempts)
			}
		})
	}
}
