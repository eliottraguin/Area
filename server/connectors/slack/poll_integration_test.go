package slack

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func TestHistoryRequestsAndGrantRecovery(t *testing.T) {
	access, user, _ := ownerGrant(t)
	s := channelSource{access}
	req := hooks.PollRequest{Owner: user, Tenant: "T1", Parameters: map[string]any{"channel": "G123"}, Since: time.UnixMicro(10000001)}
	status := http.StatusOK
	retryAfter := "42"
	body := `{"ok":true,"messages":[],"response_metadata":{"next_cursor":"page2"}}`
	refreshBody := `{"ok":true,"access_token":"new","refresh_token":"rotated","expires_in":3600}`
	token, latest, cursor := "owner-token", "", ""
	var nextBody string
	var reads, refreshes int
	client := &http.Client{Transport: oauthTransport(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		reply := func(code int, data string) *http.Response {
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After": {retryAfter}}, Body: io.NopCloser(strings.NewReader(data)), Request: r}
		}
		if r.URL.Path == "/api/oauth.v2.access" {
			refreshes++
			if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") == "" {
				t.Fatal("missing rotation request")
			}
			if nextBody != "" {
				token, status, body, nextBody = "new", http.StatusOK, nextBody, ""
			}
			return reply(http.StatusOK, refreshBody), nil
		}
		reads++
		if r.Method != http.MethodPost || r.URL.String() != "https://slack.com/api/conversations.history" || r.Header.Get("Authorization") != "Bearer "+token || r.PostForm.Has("token") {
			t.Fatal("wrong Slack history endpoint or authorization")
		}
		for k, want := range map[string]string{"channel": "G123", "oldest": "10.000000", "latest": latest, "inclusive": "0", "limit": "15", "cursor": cursor, "include_all_metadata": "0"} {
			if r.PostForm.Get(k) != want {
				t.Fatalf("unexpected %s in history request", k)
			}
		}
		if status == 0 {
			return nil, context.DeadlineExceeded
		}
		return reply(status, body), nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	poll := func() hooks.Page {
		t.Helper()
		page, err := s.poll(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		req.Cursor = page.Next
		return page
	}
	if page := poll(); !page.More || len(page.Occurrences) != 0 {
		t.Fatal("lost empty continuation")
	}
	cursor = "page2"
	body = `{"ok":false,"error":"invalid_cursor"}`
	if page := poll(); !page.More || strings.Contains(page.Next, cursor) {
		t.Fatal("expired cursor did not recover")
	}
	cursor = ""
	body = `{"ok":true,"messages":[{"type":"message","ts":"11.000002","text":"report","user":"U1"}],"has_more":true}`
	if page := poll(); !page.More || len(page.Occurrences) != 1 {
		t.Fatal("first page not accepted")
	}
	latest = "11.000002"
	for _, tc := range []struct {
		status     int
		body, code string
		permanent  bool
	}{
		{0, "", "slack_unavailable", false},
		{http.StatusOK, "{", "slack_unavailable", false},
		{http.StatusOK, `{"ok":true}`, "invalid_slack_page", false},
		{http.StatusOK, `{"ok":true,"messages":[{"text":"` + strings.Repeat("x", 1<<20) + `"}]}`, "invalid_slack_page", false},
		{http.StatusOK, `{"ok":false,"error":"missing_scope"}`, "slack_missing_scope", true},
		{http.StatusOK, `{"ok":false,"error":"not_in_channel"}`, "slack_channel_unavailable", true},
		{http.StatusForbidden, "private-data", "insufficient_permissions", true},
		{http.StatusTooManyRequests, "private-data", "rate_limited", false},
		{http.StatusServiceUnavailable, "private-data", "slack_unavailable", false},
	} {
		status, body = tc.status, tc.body
		page, err := s.poll(ctx, req)
		delay := checkSlackFailure(t, err, tc.code, tc.permanent)
		if page.Next != "" || len(page.Occurrences) != 0 {
			t.Fatal("advanced after error")
		}
		if tc.status == http.StatusTooManyRequests && delay != 42*time.Second {
			t.Fatal("lost retry delay")
		}
	}
	status = http.StatusTooManyRequests
	for _, delay := range []string{"-1", "0", "yesterday", "18446744075", "99999999999999999999"} {
		retryAfter = delay
		_, err := s.poll(ctx, req)
		checkSlackFailure(t, err, "rate_limit_invalid", true)
	}
	retryAfter = ""
	if _, err := s.poll(ctx, req); checkSlackFailure(t, err, "rate_limited", false) != time.Minute {
		t.Fatal("expected a safe delay when Slack omitted Retry-After")
	}
	status, body, nextBody = http.StatusOK, `{"ok":false,"error":"token_expired"}`, `{"ok":true,"messages":[]}`
	if page := poll(); page.More || page.Next != `{"after":11000002}` || refreshes != 1 {
		t.Fatal("lost progress after refresh")
	}
	req.Cursor = ""
	latest = ""
	status, body, nextBody = http.StatusUnauthorized, "private-data", `{"ok":true,"messages":[]}`
	if page := poll(); page.More || page.Next != `{"after":10000000}` || refreshes != 2 {
		t.Fatal("did not retry a rejected HTTP request after renewal")
	}
	// Repeated expirations must not cause an unbounded retry loop.
	before := reads
	body = `{"ok":false,"error":"token_expired"}`
	_, err := s.poll(ctx, req)
	checkSlackFailure(t, err, oauthflow.CodeAccessRenewed, false)
	if reads != before+2 {
		t.Fatal("expected one retry")
	}
	// The old response must not invalidate a newly rotated credential.
	err = s.readError(ctx, user, "owner-token", slackapi.SlackErrorResponse{Err: "invalid_auth"})
	checkSlackFailure(t, err, "reconnect_required", true)
	refreshBody = `{"ok":false,"error":"internal_error"}`
	body = `{"ok":false,"error":"token_expired"}`
	_, err = s.poll(ctx, req)
	checkSlackFailure(t, err, oauthflow.CodeAccessRefreshFailed, false)
	refreshBody = `{"ok":false,"error":"invalid_refresh_token"}`
	_, err = s.poll(ctx, req)
	checkSlackFailure(t, err, "reconnect_required", true)
	before = reads
	_, err = s.poll(ctx, req)
	checkSlackFailure(t, err, "reconnect_required", true)
	services, err := connections.ListServices(ctx, access.Pool, user)
	if err != nil || len(services) != 1 || !services[0].ReconnectRequired || reads != before {
		t.Fatal("rejected grant remained active")
	}
}
