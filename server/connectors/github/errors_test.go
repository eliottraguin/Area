package github

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestRefusals(t *testing.T) {
	for status, code := range map[int]string{401: "reconnect_required", 403: "insufficient_permissions", 404: "repository_unavailable", 410: "issues_disabled", 422: "invalid_value", 400: "reaction_failed"} {
		if f := refusal(status); !f.Permanent || f.Code != code || f.Message == "" {
			t.Errorf("%d: %v", status, f)
		}
	}
	for _, tc := range []struct {
		status int
		header http.Header
		want   bool
	}{
		{429, nil, true}, {403, nil, false}, {403, http.Header{"Retry-After": {"2"}}, true}, {403, http.Header{"X-Ratelimit-Remaining": {"0"}}, true}, {404, nil, false},
	} {
		res := &ghapi.Response{Response: &http.Response{StatusCode: tc.status, Header: tc.header}}
		if got := rateLimit(res, nil); (got != nil) != tc.want {
			t.Error(tc)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	for value, want := range map[string]time.Duration{"": time.Minute, "0": time.Second, "2": 2 * time.Second, "7200": 2 * time.Hour, "bad": 0, "-1": 0} {
		delay, err := retryDelay(http.Header{"Retry-After": {value}})
		if (err != nil) != (want == 0) || delay != want {
			t.Errorf("%q: %v %v", value, delay, err)
		}
	}
	if _, err := retryDelay(http.Header{"X-Ratelimit-Reset": {"bad"}, "X-Ratelimit-Remaining": {"0"}}); err == nil {
		t.Error("invalid reset accepted")
	}
}

func TestSDKRateLimit(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/", nil)
	res := &http.Response{Request: req, StatusCode: http.StatusForbidden, Header: make(http.Header)}
	for _, err := range []error{&ghapi.RateLimitError{Response: res}, &ghapi.AbuseRateLimitError{Response: res}} {
		for _, delay := range []time.Duration{time.Minute, 7 * time.Second} {
			res.Header.Del("Retry-After")
			if delay != time.Minute {
				res.Header.Set("Retry-After", "7")
			}
			f := rateLimit(nil, fmt.Errorf("wrapped: %w", err))
			if f == nil || f.Permanent || f.Code != "rate_limited" || f.RetryAfter != delay {
				t.Fatalf("%T: %v, want %v", err, f, delay)
			}
		}
	}
	if rateLimit(nil, errors.New("network")) != nil {
		t.Fatal("transport error treated as a rate limit")
	}
}

func TestWriteError(t *testing.T) {
	for _, tc := range []struct {
		status int
		err    error
		code   string
	}{
		{201, nil, ""},
		{201, errors.New("invalid JSON"), "issue_outcome_unknown"},
		{200, nil, "issue_outcome_unknown"},
		{202, &ghapi.AcceptedError{}, "issue_outcome_unknown"},
		{204, nil, "issue_outcome_unknown"},
		{299, nil, "issue_outcome_unknown"},
		{403, nil, "insufficient_permissions"},
		{408, nil, "issue_outcome_unknown"},
		{503, nil, "issue_outcome_unknown"},
	} {
		res := &ghapi.Response{Response: &http.Response{StatusCode: tc.status}}
		err := writeError(res, tc.err, uncertainIssue)
		if tc.code == "" && err == nil {
			continue
		}
		var f *engine.NodeError
		if !errors.As(err, &f) || f.Code != tc.code || !f.Permanent {
			t.Errorf("status %d: %v, want %q", tc.status, err, tc.code)
		}
	}
}
