package github

import (
	"net/http"
	"testing"
	"time"

	ghapi "github.com/google/go-github/v82/github"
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
		if limited(&ghapi.Response{Response: &http.Response{StatusCode: tc.status, Header: tc.header}}) != tc.want {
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
	if _, err := retryDelay(http.Header{"X-Ratelimit-Reset": {"bad"}}); err == nil {
		t.Error("invalid reset accepted")
	}
}
