package connectors_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// Exercise the actual periodic dispatcher, River queues, condition and GitHub
// connector. Only the two external HTTP providers are replaced.
func TestGmailPollingToGitHub(t *testing.T) {
	_, runtimeURL := dbtest.New(t)
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	key := [32]byte{9}
	cfg := testRuntime(t, pool, key)
	logger := slog.New(slog.DiscardHandler)
	events, err := hooks.NewService(pool, logger)
	if err != nil {
		t.Fatal(err)
	}
	var auth connections.Authorization
	err = pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email) VALUES ('poll@example.test') RETURNING id)
 INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, make([]byte, 32)).Scan(&auth.UserID, &auth.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range []string{"gmail", "github"} {
		if err := connections.StoreToken(ctx, pool, key, auth, service, &oauth2.Token{AccessToken: "access-" + service}); err != nil {
			t.Fatal(err)
		}
	}
	store := workflows.NewStore(pool, cfg.Services)
	saved, problems, err := store.Create(ctx, auth.UserID, workflows.Definition{
		Name: "Inbox triage", Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"},
		Condition: &workflows.Condition{ID: "is_bug", Left: "{{ mail.subject }} {{ mail.body }}", Operator: "contains_word", Right: "bug",
			Then: []workflows.Node{{ID: "issue", Service: "github", Capability: "issue.create", Parameters: map[string]any{
				"repository": "team/triage", "title": "{{ mail.subject }}", "body": "{{ mail.body }}",
			}}}}})
	if err != nil || len(problems) > 0 {
		t.Fatalf("create: %v %v", err, problems)
	}
	setEnabled := func(on bool) {
		t.Helper()
		if _, p, err := store.SetEnabled(ctx, auth.UserID, saved.ID, on); err != nil || len(p) > 0 {
			t.Fatalf("enable: %v %v", err, p)
		}
	}
	setEnabled(true)
	var posts, history atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reply := func(status int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		if req.URL.Host == "api.github.com" && req.Method == http.MethodPost && req.URL.Path == "/repos/team/triage/issues" {
			posts.Add(1)
			var input map[string]string
			if req.Header.Get("Authorization") != "Bearer access-github" || json.NewDecoder(req.Body).Decode(&input) != nil || input["title"] != "Report" || !strings.HasPrefix(input["body"], "A BUG here\n\n<!-- AREA-Trace:") {
				t.Error("wrong GitHub grant or issue")
			}
			return reply(http.StatusCreated, `{"number":5,"title":"Report","html_url":"https://github.com/team/triage/issues/5"}`)
		}
		if req.URL.Host != "gmail.googleapis.com" || req.Header.Get("Authorization") != "Bearer access-gmail" {
			t.Error("unexpected provider or grant")
		}
		q := req.URL.Query()
		switch path := strings.TrimPrefix(req.URL.Path, "/gmail/v1/users/me/"); path {
		case "profile":
			return reply(http.StatusOK, `{"historyId":"100"}`)
		case "messages":
			if q.Get("labelIds") != "INBOX" || !strings.HasPrefix(q.Get("q"), "after:") {
				t.Error("unbounded inbox scan")
			}
			return reply(http.StatusOK, `{"messages":[{"id":"old"}]}`)
		case "history":
			if q.Get("startHistoryId") != "100" || q.Get("historyTypes") != "messageAdded" {
				t.Error("skipped a page")
			}
			if history.Add(1) == 1 {
				return reply(http.StatusServiceUnavailable, "unavailable")
			}
			if q.Get("pageToken") == "" {
				return reply(http.StatusOK, `{"historyId":"123","nextPageToken":"more","history":[{"messagesAdded":[{"message":{"id":"a"}}]}]}`)
			}
			if q.Get("pageToken") != "more" {
				t.Error("wrong page token")
			}
			return reply(http.StatusOK, `{"historyId":"124","history":[{"messagesAdded":[{"message":{"id":"a"}},{"message":{"id":"invalid"}},{"message":{"id":"b"}}]}]}`)
		case "messages/a", "messages/b", "messages/old", "messages/invalid":
			id := strings.TrimPrefix(path, "messages/")
			if id == "invalid" {
				return reply(http.StatusOK, fmt.Sprintf(`{"id":"invalid","internalDate":"%d","labelIds":["INBOX"],"payload":{"mimeType":"text/plain","headers":[{"name":"Content-Type","value":"text/plain; charset=not-a-charset"}],"body":{"data":"cHJpdmF0ZQ"}}}`, time.Now().Add(time.Second).UnixMilli()))
			}
			body := "A BUG here"
			if id == "b" {
				body = "debug here"
			}
			date := time.Now().Add(time.Second).UnixMilli()
			if id == "old" {
				date = 1
			}
			return reply(http.StatusOK, fmt.Sprintf(`{"id":%q,"internalDate":"%d","labelIds":["INBOX"],"payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"Report"}],"body":{"data":%q}}}`, id, date, base64.RawURLEncoding.EncodeToString([]byte(body))))
		default:
			t.Errorf("unexpected path %s", path)
			return reply(http.StatusNotFound, "")
		}
	})}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	poll := func() error { _, err := events.Poll(ctx, saved.ID, cfg.Pollers); return err }
	if err := poll(); err != nil {
		t.Fatal(err)
	}
	if err := poll(); err != nil {
		t.Fatal(err)
	}
	before, err := events.Cursor(ctx, saved.ID)
	if err != nil || before == "" {
		t.Fatal("missing initial cursor")
	}
	if poll() == nil {
		t.Fatal("failed provider request acknowledged")
	}
	if after, err := events.Cursor(ctx, saved.ID); err != nil || before != after {
		t.Fatal("advanced after failure")
	}
	// The leader may lack this trigger. A second worker advertises the
	// Gmail queue and must still process jobs scheduled by the first.
	firstWorker, err := worker.NewClient(pool, logger, key, nil, cfg.Config, nil, worker.DefaultMaxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	firstDone, firstCancel := firstWorker.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobCancelled)
	defer firstCancel()
	if err := firstWorker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := firstWorker.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	// With no compatible worker, the poll remains queued until one starts.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var pending bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM river_job
			WHERE kind='poll_trigger' AND state='available' AND args->>'workflow_id'=$1)`, saved.ID).Scan(&pending)
		if err != nil {
			t.Fatal(err)
		}
		if pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("poll was not queued while the compatible worker was offline")
		}
		time.Sleep(25 * time.Millisecond)
	}
	jobs, err := worker.NewClient(pool, logger, key, nil, cfg.Config, cfg.Pollers, worker.DefaultMaxWorkers)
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
	timeout := time.After(20 * time.Second)
	for runs := 0; runs < 3; {
		select {
		case e := <-done:
			if e.Kind == river.EventKindJobFailed {
				t.Fatalf("failed %s: %v", e.Job.Kind, e.Job.Errors)
			}
			if e.Job.Kind == "workflow_run" && (e.Kind == river.EventKindJobCompleted || e.Kind == river.EventKindJobCancelled) {
				runs++
			}
		case e := <-firstDone:
			if e.Kind == river.EventKindJobFailed {
				t.Fatalf("failed %s: %v", e.Job.Kind, e.Job.Errors)
			}
			if e.Job.Kind == "workflow_run" && (e.Kind == river.EventKindJobCompleted || e.Kind == river.EventKindJobCancelled) {
				runs++
			}
		case <-timeout:
			t.Fatal("worker did not finish both runs")
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM runs WHERE status='succeeded'`).Scan(&n); err != nil || n != 2 || posts.Load() != 1 || history.Load() != 3 {
		t.Fatalf("got %d successful runs, %d issues and %d history requests: %v", n, posts.Load(), history.Load(), err)
	}
	var invalidCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM runs r JOIN hook_events e ON e.id=r.event_id
		WHERE r.status='failed' AND e.payload = '{"_area_trigger_error":"invalid_message_encoding"}'::jsonb`).Scan(&invalidCount); err != nil || invalidCount != 1 {
		t.Fatalf("invalid message run: count=%d, err=%v", invalidCount, err)
	}
	// An old poll cannot apply to a new activation, even if the workflow is enabled again.
	source := hooks.Source{Service: "gmail", Capability: "message.received"}
	stale := hooks.Pollers{source: func(context.Context, hooks.PollRequest) (hooks.Page, error) {
		setEnabled(false)
		setEnabled(true)
		return hooks.Page{Next: "stale"}, nil
	}}
	if _, err := events.Poll(ctx, saved.ID, stale); err != nil {
		t.Fatal(err)
	}
	if after, err := events.Cursor(ctx, saved.ID); err != nil || !strings.Contains(after, "124") {
		t.Fatal("stale page committed")
	}
	setEnabled(false)
	if ids, err := events.PollTargets(ctx); err != nil || len(ids) != 0 {
		t.Fatal("disabled workflow still polled")
	}
}
