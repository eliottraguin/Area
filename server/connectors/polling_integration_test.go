package connectors_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// Exercise the real dispatcher, River, GitHub creation and threaded Gmail
// reply. History delivers the same report on two successive pages. Only
// HTTP at the two provider boundaries is simulated.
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
			Then: []workflows.Node{
				{ID: "issue", Service: "github", Capability: "issue.create", Parameters: map[string]any{
					"repository": "team/triage", "title": "{{ mail.subject }}", "body": "{{ mail.body }}",
				}},
				{ID: "reply", Service: "gmail", Capability: "mail.response", Parameters: map[string]any{
					"message_id": "{{ mail.message_id }}", "body": "Track your report at {{ issue.url }}",
				}},
			}}})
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
	var posts, history, replies atomic.Int32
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
			return reply(http.StatusOK, `{"historyId":"124","history":[{"messagesAdded":[{"message":{"id":"a"}},{"message":{"id":"bounce"}},{"message":{"id":"invalid"}},{"message":{"id":"b"}}]}]}`)
		case "messages/bounce":
			return reply(http.StatusOK, fmt.Sprintf(`{"id":"bounce","internalDate":"%d","labelIds":["INBOX"],"payload":{"headers":[{"name":"Content-Type","value":"multipart/report; report-type=delivery-status"},{"name":"Subject","value":"BUG undelivered"}]}}`, time.Now().UnixMilli()))
		case "messages/send":
			replies.Add(1)
			checkGmailReply(t, req)
			return reply(http.StatusOK, `{"id":"sent","threadId":"discussion"}`)
		case "messages/a", "messages/b", "messages/old", "messages/invalid":
			if q.Get("format") == "metadata" {
				if path != "messages/a" || req.Method != http.MethodGet {
					t.Error("reply used the wrong source message")
				}
				return reply(http.StatusOK, `{"id":"a","threadId":"discussion","payload":{"headers":[
                    {"name":"From","value":"Reporter <from@example.test>"},
                    {"name":"Reply-To","value":"support@example.test"},
                    {"name":"Subject","value":"Report"},
                    {"name":"Message-ID","value":"<report@example.test>"},
                    {"name":"References","value":"<first@example.test>"}
                ]}}`)
			}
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
	if err := jobs.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := jobs.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	// The second page is snoozed and can be dispatched to either worker.
	// Wait for durable results, including the expected encoding failure.
	deadline = time.Now().Add(45 * time.Second)
	for {
		var finished, total, failures int
		err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('succeeded','failed')), count(*),
            (SELECT count(*) FROM river_job WHERE state IN ('retryable','discarded')) FROM runs`).Scan(&finished, &total, &failures)
		if err != nil {
			t.Fatal(err)
		}
		if failures > 0 || total > 3 || time.Now().After(deadline) {
			t.Fatalf("expected 3 finished runs, got %d/%d, failed jobs=%d, history requests=%d", finished, total, failures, history.Load())
		}
		if finished == 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM runs WHERE status='succeeded'`).Scan(&n); err != nil || n != 2 || posts.Load() != 1 || history.Load() != 3 {
		t.Fatalf("got %d successful runs, %d issues and %d history requests: %v", n, posts.Load(), history.Load(), err)
	}
	var replyOK bool
	if err := pool.QueryRow(ctx, `SELECT output = '{"message_id":"sent","thread_id":"discussion"}'::jsonb
		FROM run_checkpoints WHERE node_key='reply' AND status='succeeded'`).Scan(&replyOK); err != nil || !replyOK || replies.Load() != 1 {
		t.Fatalf("reply checkpoint valid=%v, deliveries=%d: %v", replyOK, replies.Load(), err)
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

func checkGmailReply(t *testing.T, req *http.Request) {
	t.Helper()
	var sent struct {
		Raw      string
		ThreadID string `json:"threadId"`
	}
	if req.Method != http.MethodPost || json.NewDecoder(req.Body).Decode(&sent) != nil || sent.ThreadID != "discussion" {
		t.Error("missing original thread")
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(sent.Raw)
	if err != nil {
		t.Error(err)
		return
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Error(err)
		return
	}
	for name, want := range map[string]string{
		"To": "<support@example.test>", "Subject": "Report",
		"In-Reply-To":    "<report@example.test>",
		"References":     "<first@example.test> <report@example.test>",
		"Auto-Submitted": "auto-replied",
	} {
		if got := message.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil || string(body) != "Track your report at https://github.com/team/triage/issues/5" {
		t.Errorf("wrong reply text: %q, %v", body, err)
	}
}
