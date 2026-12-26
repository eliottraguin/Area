package connectors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
	"github.com/eliottraguin/area/server/internal/workflows"
)

type githubFixture struct {
	pool   *pgxpool.Pool
	key    [32]byte
	cfg    connectors.Runtime
	events *hooks.Service
	user   string
}

func newGitHubFixture(t *testing.T) githubFixture {
	t.Helper()
	_, runtimeURL := dbtest.New(t)
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	key := [32]byte{9}
	cfg := testRuntime(t, pool, key)
	events, err := hooks.NewService(pool, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	var auth connections.Authorization
	err = pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email) VALUES ('poll@example.test') RETURNING id)
 INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, make([]byte, 32)).Scan(&auth.UserID, &auth.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := connections.StoreToken(ctx, pool, key, auth, "github", &oauth2.Token{AccessToken: "access-github"}); err != nil {
		t.Fatal(err)
	}
	return githubFixture{pool, key, cfg, events, auth.UserID}
}

// Each call starts a fresh River client and waits for the expected job to finish.
func (f githubFixture) runUntil(t *testing.T, ctx context.Context, kind string, want river.EventKind) {
	t.Helper()
	jobs, err := worker.NewClient(f.pool, slog.New(slog.DiscardHandler), f.key, nil, f.cfg.Config, f.cfg.Pollers, worker.DefaultMaxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	done, cancel := jobs.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobCancelled)
	defer cancel()
	if err := jobs.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := jobs.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case event := <-done:
			if event.Job.Kind == kind && event.Kind == want {
				return
			}
			if event.Kind != river.EventKindJobCompleted || event.Job.Kind == kind {
				t.Fatalf("unexpected %s for %s: %v", event.Kind, event.Job.Kind, event.Job.Errors)
			}
		case <-timeout:
			t.Fatalf("worker timeout waiting for %s", kind)
		}
	}
}

func (f githubFixture) copyWorkflow(t *testing.T, from, to string) string {
	store := workflows.NewStore(f.pool, f.cfg.Services)
	t.Helper()
	saved, problems, err := store.Create(t.Context(), f.user, workflows.Definition{
		Name: from, Trigger: workflows.Node{ID: "opened", Service: "github", Capability: "issue.opened", Parameters: map[string]any{"repository": from}},
		Reactions: []workflows.Node{{ID: "copy", Service: "github", Capability: "issue.create", Parameters: map[string]any{"repository": to, "title": "Report", "body": "{{ opened.body }}"}}}})
	if err != nil || len(problems) > 0 {
		t.Fatal(problems, err)
	}
	if _, p, err := store.SetEnabled(t.Context(), f.user, saved.ID, true); err != nil || len(p) > 0 {
		t.Fatal(p, err)
	}
	return saved.ID
}
func TestGitHubLoopAfterRestart(t *testing.T) {
	f := newGitHubFixture(t)
	forward := f.copyWorkflow(t, "team/a", "team/b")
	reverse := f.copyWorkflow(t, "team/b", "team/a")
	created := time.Now().UTC().Add(time.Second).Format(time.RFC3339)
	var posts atomic.Int32
	var copied atomic.Pointer[string]
	var restarted atomic.Bool
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reply := func(status int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		switch req.Method + " " + req.URL.Path {
		case "GET /repos/team/a/issues":
			return reply(http.StatusOK, fmt.Sprintf(`[{"id":1,"number":1,"created_at":%q,"title":"Report","body":"text","html_url":"https://github.com/team/a/issues/1"}]`, created))
		case "POST /repos/team/b/issues":
			posts.Add(1)
			var input struct{ Body string }
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			copied.Store(&input.Body)
			return reply(http.StatusCreated, `{"number":2,"title":"Report","html_url":"https://github.com/team/b/issues/2"}`)
		case "GET /repos/team/b/issues":
			if !restarted.Load() {
				return reply(http.StatusOK, "[]")
			}
			body, err := json.Marshal(*copied.Load())
			if err != nil {
				t.Error(err)
			}
			return reply(http.StatusOK, fmt.Sprintf(`[{"id":2,"number":2,"created_at":%q,"title":"Report","body":%s,"html_url":"https://github.com/team/b/issues/2"}]`, created, body))
		default:
			t.Error("unexpected request", req.Method, req.URL.Path)
			return reply(http.StatusForbidden, "{}")
		}
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	f.runUntil(t, ctx, "workflow_run", river.EventKindJobCompleted)
	if copied.Load() == nil {
		t.Fatal("missing copy")
	}
	restarted.Store(true)
	f.runUntil(t, ctx, "workflow_run", river.EventKindJobCancelled)
	history := engine.NewHistory(f.pool)
	for id, status := range map[string]string{forward: "succeeded", reverse: "failed"} {
		runs, _, err := history.List(ctx, f.user, id, 10, "")
		if err != nil || len(runs) != 1 || runs[0].Status != status {
			t.Fatal(runs, err)
		}
		run, err := history.Get(ctx, f.user, runs[0].ID)
		if err != nil || len(run.Nodes) != 2 || run.Nodes[0].Output["body"] != "text" || run.Nodes[0].Output[engine.TriggerTraceKey] != nil {
			t.Fatal(run, err)
		}
		if id == reverse && (run.Nodes[1].Error == nil || run.Nodes[1].Error.Code != "workflow_loop_detected") {
			t.Fatal(run)
		}
	}
	if posts.Load() != 1 {
		t.Fatal("unexpected copies", posts.Load())
	}
}

func TestGitHubInvalidPagePreservesCursor(t *testing.T) {
	f := newGitHubFixture(t)
	id := f.copyWorkflow(t, "team/a", "team/b")
	created := time.Now().UTC().Add(time.Second).Format(time.RFC3339)
	var calls int
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		header := make(http.Header)
		body := "[]"
		if calls == 1 {
			header.Set("Link", `<https://api.github.com/repos/team/a/issues?page=2>; rel="next"`)
		} else {
			if req.URL.Query().Get("page") != "2" {
				t.Error("lost page position", req.URL)
			}
			body = fmt.Sprintf(`[{"id":1,"number":1,"created_at":%q,"title":"Report","html_url":"https://github.com/team/a/issues/1"}]`, created)
			if calls == 2 {
				header.Set("Link", `<https://api.github.com/repos/team/a/issues?page=bad>; rel="next"`)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	if more, err := f.events.Poll(ctx, id, f.cfg.Pollers); err != nil || !more {
		t.Fatal(more, err)
	}
	before, err := f.events.Cursor(ctx, id)
	if err != nil || before == "" {
		t.Fatal(before, err)
	}
	var failure *engine.NodeError
	if _, err := f.events.Poll(ctx, id, f.cfg.Pollers); !errors.As(err, &failure) || failure.Code != "invalid_issue_page" {
		t.Fatal(err)
	}
	if after, err := f.events.Cursor(ctx, id); err != nil || after != before {
		t.Fatal("cursor changed", after, err)
	}
	history := engine.NewHistory(f.pool)
	runs, _, err := history.List(ctx, f.user, id, 10, "")
	if err != nil || len(runs) != 1 || runs[0].Status != "failed" {
		t.Fatal(runs, err)
	}
	if more, err := f.events.Poll(ctx, id, f.cfg.Pollers); err != nil || more {
		t.Fatal(more, err)
	}
	runs, _, err = history.List(ctx, f.user, id, 10, "")
	if err != nil || len(runs) != 2 || runs[0].Status != "queued" || calls != 3 {
		t.Fatal(runs, calls, err)
	}
}
