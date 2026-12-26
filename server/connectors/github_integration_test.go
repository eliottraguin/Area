package connectors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// Exercise the actual periodic dispatcher, River queues and GitHub
// connector. Only GitHub HTTP is replaced.
func TestGitHubIssueWorkflow(t *testing.T) {
	f := newGitHubFixture(t)
	ctx := t.Context()
	store := workflows.NewStore(f.pool, f.cfg.Services)
	const repo = "team/triage"
	saved, problems, err := store.Create(ctx, f.user, workflows.Definition{
		Name: "New issue", Trigger: workflows.Node{ID: "opened", Service: "github", Capability: "issue.opened", Parameters: map[string]any{"repository": repo}},
		Reactions: []workflows.Node{{ID: "reply", Service: "github", Capability: "issue.comment", Parameters: map[string]any{"repository": repo, "number": "{{ opened.number }}", "body": "Triage {{ opened.url }}"}}}})
	if err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}
	if _, p, err := store.SetEnabled(ctx, f.user, saved.ID, true); err != nil || len(p) > 0 {
		t.Fatal(p, err)
	}

	const issueURL = "https://github.com/team/triage/issues/42"
	const commentURL = issueURL + "#issuecomment-123"
	created := time.Now().UTC().Add(time.Second).Format(time.RFC3339)
	var posts, reads, status, postStatus atomic.Int32
	status.Store(200)
	postStatus.Store(201)
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer access-github" {
			t.Error("wrong GitHub grant or destination")
		}
		reply := func(code int32, body string) (*http.Response, error) {
			return &http.Response{StatusCode: int(code), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		switch req.Method + " " + req.URL.Path {
		case "GET /repos/team/triage/issues":
			reads.Add(1)
			if status.Load() != 200 {
				return reply(status.Load(), `{"message":"private detail"}`)
			}
			return reply(200, fmt.Sprintf(`[{"id":1234,"created_at":%q,"number":42,"title":"Bug","body":"Example","html_url":%q}]`, created, issueURL))
		case "POST /repos/team/triage/issues/42/comments":
			posts.Add(1)
			var input map[string]string
			if json.NewDecoder(req.Body).Decode(&input) != nil || input["body"] != "Triage "+issueURL {
				t.Error("wrong comment")
			}
			return reply(postStatus.Load(), `{"html_url":"`+commentURL+`"}`)
		default:
			t.Error(req.URL.Path)
			return reply(404, "{}")
		}
	})}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)

	// A new River client must scan the same issue again without dispatching
	// another run. Wait for the poll commit on each side of the restart.
	f.runUntil(t, ctx, "workflow_run", river.EventKindJobCompleted)
	f.runUntil(t, ctx, "poll_trigger", river.EventKindJobCompleted)
	history := engine.NewHistory(f.pool)
	runs, _, err := history.List(ctx, f.user, saved.ID, 10, "")
	if err != nil || len(runs) != 1 || posts.Load() != 1 || reads.Load() < 2 {
		t.Fatalf("%v runs, %d posts, %d reads: %v", runs, posts.Load(), reads.Load(), err)
	}
	run, err := history.Get(ctx, f.user, runs[0].ID)
	if err != nil || run.Status != "succeeded" || len(run.Nodes) != 2 || run.Nodes[1].Output["url"] != commentURL {
		t.Fatal(run, err)
	}
	fields := run.Nodes[0].Output
	if len(fields) != 5 || fields["body"] != "Example" || fields["repository"] != repo || fields["title"] != "Bug" || fields["url"] != issueURL || fmt.Sprint(fields["number"]) != "42" {
		t.Fatal(fields)
	}

	// A rate limit explicitly refused the write. A timeout or 5xx may
	// already have published it. Retry the same step to verify reservations.
	for _, tc := range []struct {
		status int32
		code   string
		retry  bool
	}{
		{403, "insufficient_permissions", false}, {404, "repository_unavailable", false}, {422, "invalid_value", false},
		{202, "comment_outcome_unknown", false},
		{408, "comment_outcome_unknown", false}, {503, "comment_outcome_unknown", false}, {429, "rate_limited", true},
	} {
		postStatus.Store(tc.status)
		step := engine.Reaction{UserID: f.user, Service: "github", Capability: "issue.comment", IdempotencyKey: fmt.Sprintf("%s:test%d", run.ID, tc.status),
			Parameters: map[string]any{"repository": repo, "number": 42, "body": "Triage " + issueURL}}
		_, err := f.cfg.Connector.React(ctx, step)
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != tc.code {
			t.Fatal(tc, err)
		}
		postStatus.Store(201)
		sent := posts.Load()
		_, err = f.cfg.Connector.React(ctx, step)
		if tc.retry {
			if err != nil || posts.Load() != sent+1 {
				t.Fatal("refusal kept reservation", err)
			}
		} else if !errors.As(err, &failure) || failure.Code != "comment_outcome_unknown" || posts.Load() != sent {
			t.Fatal("unsafe retry", err)
		}
	}
	sent := posts.Load()
	before, err := f.events.Cursor(ctx, saved.ID)
	if err != nil || before == "" {
		t.Fatal("missing cursor", err)
	}
	for _, tc := range []struct {
		status int32
		code   string
	}{{403, "insufficient_permissions"}, {403, "insufficient_permissions"}, {404, "repository_unavailable"}, {429, "rate_limited"}, {503, "github_unavailable"}, {401, "reconnect_required"}} {
		status.Store(tc.status)
		_, err := f.events.Poll(ctx, saved.ID, f.cfg.Pollers)
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != tc.code || strings.Contains(err.Error(), "private") {
			t.Fatal(tc, err)
		}
		if failure.Permanent && tc.status != http.StatusUnauthorized {
			// A permanent refusal suppresses further polls until the delay expires.
			count := reads.Load()
			if _, err := f.events.Poll(ctx, saved.ID, f.cfg.Pollers); err != nil || reads.Load() != count {
				t.Fatalf("poll during backoff: %v, reads %d", err, reads.Load()-count)
			}
			if _, err := f.pool.Exec(ctx, `UPDATE hook_poll_backoff SET retry_at=clock_timestamp()-interval '1 second' WHERE workflow_id=$1`, saved.ID); err != nil {
				t.Fatal(err)
			}
		}
		if after, err := f.events.Cursor(ctx, saved.ID); err != nil || after != before {
			t.Fatal("cursor changed", err)
		}
	}
	runs, _, err = history.List(ctx, f.user, saved.ID, 10, "")
	if err != nil || len(runs) != 6 || posts.Load() != sent {
		t.Fatal(runs, err)
	}
	for _, r := range runs[:5] {
		failed, err := history.Get(ctx, f.user, r.ID)
		if err != nil || failed.Status != "failed" || len(failed.Nodes) != 2 || failed.Nodes[0].Error == nil || failed.Nodes[1].Status != "skipped" {
			t.Fatal(failed, err)
		}
	}
}
