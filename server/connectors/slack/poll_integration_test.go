package slack

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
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
	limit := 15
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
		for k, want := range map[string]string{"channel": "G123", "oldest": "10.000000", "latest": latest, "inclusive": "0", "limit": strconv.Itoa(limit), "cursor": cursor, "include_all_metadata": "0"} {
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
	// Advance the database clock for this workspace between scheduled reads.
	read := func() (hooks.Page, error) {
		t.Helper()
		if _, err := access.Pool.Exec(ctx, "UPDATE slack_history_quota SET next_read_at=now() WHERE workspace='T1'"); err != nil {
			t.Fatal(err)
		}
		return s.poll(ctx, req)
	}
	deferred := func(want time.Duration) {
		t.Helper()
		page, err := read()
		var wait *hooks.PollDeferred
		if !errors.As(err, &wait) || wait.Delay != want || page.Next != "" {
			t.Fatalf("expected delay %s, got %v", want, err)
		}
	}
	poll := func() hooks.Page {
		t.Helper()
		page, err := read()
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
		{http.StatusOK, `{"ok":false,"error":"missing_scope"}`, "slack_missing_scope", true},
		{http.StatusOK, `{"ok":false,"error":"not_in_channel"}`, "slack_channel_unavailable", true},
		{http.StatusForbidden, "private-data", "insufficient_permissions", true},
		{http.StatusServiceUnavailable, "private-data", "slack_unavailable", false},
	} {
		status, body = tc.status, tc.body
		page, err := read()
		checkSlackFailure(t, err, tc.code, tc.permanent)
		if page.Next != "" || len(page.Occurrences) != 0 {
			t.Fatal("advanced after error")
		}
	}
	status, retryAfter = http.StatusTooManyRequests, "121"
	deferred(121 * time.Second)
	if err := s.reserveHistory(ctx, "T1"); err == nil {
		t.Fatal("quota was not shared")
	}
	for _, delay := range []string{"-1", "0", "yesterday", "18446744075", "99999999999999999999"} {
		retryAfter = delay
		_, err := read()
		checkSlackFailure(t, err, "rate_limit_invalid", true)
	}
	retryAfter = ""
	deferred(time.Minute)
	status, body, nextBody = http.StatusOK, `{"ok":false,"error":"token_expired"}`, `{"ok":true,"messages":[]}`
	deferred(time.Minute)
	if page := poll(); page.More || page.Next != `{"after":11000002}` || refreshes != 1 {
		t.Fatal("lost progress after refresh")
	}
	req.Cursor = ""
	latest = ""
	status, body, nextBody = http.StatusUnauthorized, "private-data", `{"ok":true,"messages":[]}`
	deferred(time.Minute)
	if page := poll(); page.More || page.Next != `{"after":10000000}` || refreshes != 2 {
		t.Fatal("did not retry a rejected HTTP request after renewal")
	}
	// A large page shrinks across restarts without moving the time boundary.
	body = `{"ok":true,"messages":[{"text":"` + strings.Repeat("x", 1<<20) + `"}]}`
	for _, next := range []int{7, 3, 1} {
		page := poll()
		pos, err := readCursor(req)
		if err != nil || !page.More || len(page.Occurrences) != 0 || pos.After != 10000000 || pos.Limit != next {
			t.Fatal(page, err)
		}
		limit = next
	}
	_, tooLarge := read()
	checkSlackFailure(t, tooLarge, "invalid_slack_page", false)
	body = `{"ok":true,"messages":[{"type":"message","user":"U1","text":"ok","ts":"11.000001"}]}`
	if page := poll(); page.More || len(page.Occurrences) != 1 || page.Next != `{"after":11000001}` {
		t.Fatal("failed to resume small page")
	}
	req.Cursor = ""
	limit = 15
	// Repeated expirations must not cause an unbounded retry loop.
	before := reads
	body = `{"ok":false,"error":"token_expired"}`
	deferred(time.Minute)
	if reads != before+1 {
		t.Fatal("retried before the next quota slot")
	}
	// The old response must not invalidate a newly rotated credential.
	err := s.readError(ctx, user, "owner-token", slackapi.SlackErrorResponse{Err: "invalid_auth"})
	checkSlackFailure(t, err, oauthflow.CodeAccessRenewed, false)
	refreshBody = `{"ok":false,"error":"internal_error"}`
	body = `{"ok":false,"error":"token_expired"}`
	_, err = read()
	checkSlackFailure(t, err, oauthflow.CodeAccessRefreshFailed, false)
	refreshBody = `{"ok":false,"error":"invalid_refresh_token"}`
	_, err = read()
	checkSlackFailure(t, err, "reconnect_required", true)
	before = reads
	_, err = read()
	checkSlackFailure(t, err, "reconnect_required", true)
	services, err := connections.ListServices(ctx, access.Pool, user)
	if err != nil || len(services) != 1 || !services[0].ReconnectRequired || reads != before {
		t.Fatal("rejected grant remained active")
	}
}

func TestHistoryQuotaAcrossWorkers(t *testing.T) {
	access, _, _ := ownerGrant(t)
	ctx := t.Context()
	results := make(chan error, 8)
	for range cap(results) {
		go func() { results <- (channelSource{access}).reserveHistory(ctx, "T1") }()
	}
	granted := 0
	for range cap(results) {
		err := <-results
		var wait *hooks.PollDeferred
		if err == nil {
			granted++
		} else if !errors.As(err, &wait) || wait.Delay <= 0 || wait.Delay > time.Minute {
			t.Fatal(err)
		}
	}
	if granted != 1 {
		t.Fatalf("granted %d reads", granted)
	}
	s := channelSource{access}
	if err := s.reserveHistory(ctx, "T2"); err != nil {
		t.Fatal(err)
	}
	var wait *hooks.PollDeferred
	if err := s.deferHistory(ctx, "T1", 2*time.Minute); !errors.As(err, &wait) {
		t.Fatal(err)
	}
	if err := s.reserveHistory(ctx, "T1"); !errors.As(err, &wait) || wait.Delay <= time.Minute {
		t.Fatal("lost Retry-After", err)
	}
}

func TestLateRejectionAfterConcurrentRotation(t *testing.T) {
	access, user, _ := ownerGrant(t)
	s := channelSource{access}
	req := hooks.PollRequest{Owner: user, Tenant: "T1", Parameters: map[string]any{"channel": "C123"}, Since: time.Unix(1, 0)}
	reads := 0
	client := &http.Client{Transport: oauthTransport(func(r *http.Request) (*http.Response, error) {
		reply := func(body string) *http.Response {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
		}
		if r.URL.Path == "/api/oauth.v2.access" {
			return reply(`{"ok":true,"access_token":"rotated","refresh_token":"next","expires_in":3600}`), nil
		}
		reads++
		if reads == 1 {
			if _, err := connections.RefreshRejected(r.Context(), access.Pool, access.Key, user, "slack", "owner-token", access.Refresher); err != nil {
				t.Fatal(err)
			}
			return reply(`{"ok":false,"error":"invalid_auth"}`), nil
		}
		if r.Header.Get("Authorization") != "Bearer rotated" {
			t.Fatal("old credential reused")
		}
		return reply(`{"ok":true,"messages":[{"type":"message","user":"U1","text":"ok","ts":"11.000001"}]}`), nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	var wait *hooks.PollDeferred
	if page, err := s.poll(ctx, req); !errors.As(err, &wait) || page.Next != "" {
		t.Fatal("late rejection should defer", err)
	}
	if _, err := access.Pool.Exec(ctx, "UPDATE slack_history_quota SET next_read_at=now()"); err != nil {
		t.Fatal(err)
	}
	if page, err := s.poll(ctx, req); err != nil || len(page.Occurrences) != 1 || reads != 2 {
		t.Fatal("failed to retry the same page", err)
	}
}
