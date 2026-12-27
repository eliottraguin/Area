package slack

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestHistoryFailures(t *testing.T) {
	s := channelSource{}
	for code, reasons := range map[string][]string{
		"slack_channel_unavailable": {"channel_not_found", "not_in_channel", "is_archived", "channel_is_limited_access"},
		"insufficient_permissions": {"no_permission", "restricted_action", "access_denied", "ekm_access_denied", "not_allowed_token_type",
			"accesslimited", "enterprise_is_restricted", "team_access_not_granted", "two_factor_setup_required"},
		"slack_missing_scope": {"missing_scope"},
		"reconnect_required":  {"invalid_auth", "account_inactive", "not_authed", "token_revoked"},
	} {
		for _, reason := range reasons {
			t.Run(reason, func(t *testing.T) {
				err := s.readError(t.Context(), "owner", "", slackapi.SlackErrorResponse{Err: reason})
				checkSlackFailure(t, err, code, true)
			})
		}
	}
	for _, tc := range []struct {
		err       error
		code      string
		permanent bool
		retry     time.Duration
	}{
		{slackapi.StatusCodeError{Code: http.StatusForbidden, Status: "private-data"}, "insufficient_permissions", true, 0},
		{slackapi.StatusCodeError{Code: http.StatusNotFound, Status: "private-data"}, "slack_channel_unavailable", true, 0},
		{slackapi.StatusCodeError{Code: http.StatusServiceUnavailable, Status: "private-data"}, "slack_unavailable", false, 0},
		{slackapi.SlackErrorResponse{Err: "private-data"}, "slack_unavailable", false, 0},
		{slackapi.SlackErrorResponse{Err: "invalid_ts_latest"}, "invalid_slack_page", false, 0},
		{slackapi.SlackErrorResponse{Err: "invalid_ts_oldest"}, "invalid_slack_page", false, 0},
		{slackapi.SlackErrorResponse{Err: "invalid_cursor"}, "invalid_slack_page", false, 0},
		{slackapi.SlackErrorResponse{Err: "ratelimited"}, "rate_limited", false, time.Minute},
		{slackapi.SlackErrorResponse{Err: "token_expired"}, "slack_token_expired", false, 0},
		{&slackapi.RateLimitedError{RetryAfter: 17 * time.Second}, "rate_limited", false, 17 * time.Second},
		{&slackapi.RateLimitedError{RetryAfter: -time.Second}, "rate_limit_invalid", true, 0},
		{&slackapi.RateLimitedError{}, "rate_limit_invalid", true, 0},
		{errResponseTooLarge, "invalid_slack_page", false, 0},
		{context.DeadlineExceeded, "slack_unavailable", false, 0},
		{&engine.NodeError{Code: "reconnect_required", Message: "Reconnect", Permanent: true}, "reconnect_required", true, 0},
	} {
		err := s.readError(t.Context(), "owner", "", fmt.Errorf("private-data response: %w", tc.err))
		got := checkSlackFailure(t, err, tc.code, tc.permanent)
		if got != tc.retry {
			t.Errorf("%s: delay %v, want %v", tc.code, got, tc.retry)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.readError(ctx, "owner", "", errors.New("private-data")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
