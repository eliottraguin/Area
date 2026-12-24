package gmail

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/googleapi"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestForbiddenReasons(t *testing.T) {
	for reason, code := range map[string]string{
		"insufficientPermissions":         "reconnect_required",
		"accessNotConfigured":             "gmail_api_disabled",
		"dailyLimitExceeded":              "gmail_daily_limit",
		"domainPolicy":                    "gmail_domain_policy",
		"rateLimitExceeded":               "rate_limited",
		"userRateLimitExceeded":           "rate_limited",
		"private-unknown":                 "gmail_forbidden",
		"ACCESS_TOKEN_SCOPE_INSUFFICIENT": "reconnect_required",
		"SERVICE_DISABLED":                "gmail_api_disabled",
	} {
		t.Run(reason, func(t *testing.T) {
			e := &googleapi.Error{Code: http.StatusForbidden, Message: "private data"}
			if strings.Contains(reason, "_") {
				e.Details = []any{map[string]any{"reason": reason}}
			} else {
				e.Errors = []googleapi.ErrorItem{{Reason: reason}}
			}
			var failure *engine.NodeError
			err := readFailure(e, "read")
			if !errors.As(err, &failure) || failure.Code != code || failure.Permanent != (code != "rate_limited") || failure.RetryAfter != 0 {
				t.Fatalf("read: %v", err)
			}
			pollError := providerFailure(e).Error()
			if !strings.Contains(pollError, code) || strings.Contains(pollError, "private") {
				t.Fatalf("unsafe or unclear polling error: %v", pollError)
			}
		})
	}
}

func TestGmailRetryDelay(t *testing.T) {
	for input, want := range map[string]time.Duration{
		"": time.Minute, "0": time.Second, "13": 13 * time.Second,
		"invalid": time.Minute, "9223372036854775807": time.Hour + time.Second,
		"3600": time.Hour, "3601": time.Hour + time.Second,
		"18446744073709551615": time.Hour + time.Second,
	} {
		if got := retryDelay(input); got != want {
			t.Errorf("%q: got %s want %s", input, got, want)
		}
	}
	date := time.Now().UTC().Add(2 * time.Minute).Format(http.TimeFormat)
	if got := retryDelay(date); got < 115*time.Second || got > 2*time.Minute {
		t.Errorf("HTTP date: %s", got)
	}
}
