package connectors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

type slackWorkflow struct {
	pollFixture
	handler http.Handler
	id      string
}

func newSlackWorkflow(t *testing.T) slackWorkflow {
	t.Helper()
	token := connections.WithSharedIdentity(&oauth2.Token{AccessToken: "access-slack"}, connections.SharedIdentity{Tenant: "T1", Subject: "U1"})
	f := newPollFixture(t, "slack", token)
	w := slackWorkflow{pollFixture: f, handler: api.NewServer(health.NewChecker(), f.cfg.Services, slog.New(slog.DiscardHandler)).
		WithAccounts(f.pool, nil).WithWorkflows(f.pool).WithWorkflowPollers(f.cfg.Pollers).Handler()}
	const definition = `{
		"name":"Acknowledge reports",
		"trigger":{"id":"report","service_id":"slack","capability_id":"message.posted","parameters":{"channel":"C123"}},
		"reactions":[{"id":"ack","service_id":"slack","capability_id":"message.post","parameters":{
			"channel":"{{ report.channel }}","message":"Thanks {{ report.user }} for {{ report.text }} ({{ report.message_id }})"
		}}]
	}`
	var workflow api.Workflow
	w.request(t, http.MethodPost, "/workflows", definition, http.StatusCreated, &workflow)
	w.id = workflow.Id.String()
	w.request(t, http.MethodPatch, "/workflows/"+w.id, `{"enabled":true}`, http.StatusOK, &workflow)
	if !workflow.Enabled {
		t.Fatal("Slack workflow not activated")
	}
	return w
}

func (w slackWorkflow) request(t *testing.T, method, path, body string, status int, result any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+pollSession)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	if rec.Code != status || strings.Contains(rec.Body.String(), "private-data") || strings.Contains(rec.Body.String(), "access-slack") {
		t.Fatalf("%s %s: unexpected status %d or private response", method, path, rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), result); err != nil {
		t.Fatal(err)
	}
}

func (w slackWorkflow) latestRun(t *testing.T, count int) api.Run {
	t.Helper()
	var list api.RunList
	w.request(t, http.MethodGet, "/workflows/"+w.id+"/runs", "", http.StatusOK, &list)
	if len(list.Runs) != count || list.NextCursor != nil {
		t.Fatalf("runs=%d, want %d", len(list.Runs), count)
	}
	var run api.Run
	w.request(t, http.MethodGet, "/runs/"+list.Runs[0].Id.String(), "", http.StatusOK, &run)
	if len(run.Nodes) != 2 || run.Nodes[0].NodeId != "report" || run.Nodes[1].NodeId != "ack" {
		t.Fatal("unexpected run graph")
	}
	return run
}

// Simulate the next minute without sleeping in the River restart tests.
func (w slackWorkflow) advanceHistorySlot(t *testing.T) {
	t.Helper()
	tag, err := w.pool.Exec(t.Context(), "UPDATE slack_history_quota SET next_read_at=now() WHERE workspace='T1'")
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("missing history quota", err)
	}
}

func slackResponse(req *http.Request, body string) *http.Response {
	return &http.Response{Request: req, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

// Only Slack HTTP is simulated. The second worker sees the actual outgoing
// blocks, alongside a replay from a teammate or the member who authorized AREA.
func TestSlackMessageWorkflow(t *testing.T) {
	t.Run("teammate acknowledged", func(t *testing.T) { testSlackDelivery(t, "U2", false) })
	t.Run("own post accepted but receipt lost", func(t *testing.T) { testSlackDelivery(t, "U1", true) })
}

func testSlackDelivery(t *testing.T, sender string, loseReceipt bool) {
	w := newSlackWorkflow(t)
	sec := time.Now().Unix() + 1
	reportID := fmt.Sprintf("%d.000001", sec)
	ackID := fmt.Sprintf("%d.000002", sec)
	report := fmt.Sprintf(`{"type":"message","user":%q,"ts":%q,"text":"the report"}`, sender, reportID)
	var ack atomic.Pointer[string]
	var posts, reads atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil || req.URL.Host != "slack.com" || req.Header.Get("Authorization") != "Bearer access-slack" ||
			req.PostForm.Get("channel") != "C123" || req.PostForm.Has("token") {
			t.Error("wrong Slack grant, channel or endpoint")
		}
		switch req.URL.Path {
		case "/api/conversations.history":
			n := reads.Add(1)
			messages := report
			if notification := ack.Load(); notification != nil {
				if n == 2 && req.PostForm.Get("oldest") != reportID {
					t.Error("restart lost the durable cursor")
				}
				messages = *notification + "," + report
			}
			return slackResponse(req, `{"ok":true,"messages":[`+messages+`]}`), nil
		case "/api/chat.postMessage":
			posts.Add(1)
			text, blocks := req.PostForm.Get("text"), req.PostForm.Get("blocks")
			if text != "Thanks "+sender+" for the report ("+reportID+")" || !json.Valid([]byte(blocks)) {
				t.Error("wrong acknowledgement or missing blocks")
			}
			message := fmt.Sprintf(`{"type":"message","user":"U1","ts":%q,"text":%q,"blocks":%s}`, ackID, text, blocks)
			ack.Store(&message)
			if loseReceipt {
				return nil, context.DeadlineExceeded
			}
			return slackResponse(req, fmt.Sprintf(`{"ok":true,"channel":"C123","ts":%q}`, ackID)), nil
		default:
			t.Error("unexpected Slack request")
			return nil, errors.New("unexpected request")
		}
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	wantJob := river.EventKindJobCompleted
	if loseReceipt {
		wantJob = river.EventKindJobCancelled
	}
	w.runUntil(t, ctx, "workflow_run", wantJob)
	w.advanceHistorySlot(t)
	w.runUntil(t, ctx, "poll_trigger", river.EventKindJobCompleted)

	// A full replay reaches the unique constraint even without the cursor.
	if _, err := w.pool.Exec(ctx, `DELETE FROM hook_cursors WHERE workflow_id=$1`, w.id); err != nil {
		t.Fatal(err)
	}
	w.advanceHistorySlot(t)
	if more, err := w.events.Poll(ctx, w.id, w.cfg.Pollers); err != nil || more {
		t.Fatal(more, err)
	}
	run := w.latestRun(t, 1)
	want := map[string]any{"channel": "C123", "user": sender, "text": "the report", "message_id": reportID}
	if run.Nodes[0].Outputs == nil || !maps.Equal(*run.Nodes[0].Outputs, want) || posts.Load() != 1 || reads.Load() != 3 {
		t.Fatalf("status=%s, posts=%d, reads=%d", run.Status, posts.Load(), reads.Load())
	}
	if loseReceipt {
		if run.Status != "failed" || run.Nodes[1].Error == nil || run.Nodes[1].Error.Code != "message_outcome_unknown" {
			t.Fatal("lost response was not reported as an uncertain delivery")
		}
	} else if run.Status != "succeeded" || run.Nodes[1].Outputs == nil || (*run.Nodes[1].Outputs)["message_id"] != ackID {
		t.Fatal("missing acknowledgement in run history")
	}
	var jobs int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind='workflow_run'`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("jobs=%d: %v", jobs, err)
	}
	t.Logf("run=%s, one report, one acknowledgement, one run job after restart and replay", run.Id)
}

func TestSlackTriggerAccessStatus(t *testing.T) {
	w := newSlackWorkflow(t)
	body := `{"ok":true,"messages":[]}`
	reads := 0
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reads++
		if req.URL.Path != "/api/conversations.history" {
			t.Error("unexpected Slack write")
		}
		return slackResponse(req, body), nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	poll := func() error { _, err := w.events.Poll(ctx, w.id, w.cfg.Pollers); return err }
	if err := poll(); err != nil {
		t.Fatal(err)
	}
	before, err := w.events.Cursor(ctx, w.id)
	if err != nil || before == "" {
		t.Fatal("missing initial cursor", err)
	}
	var wait *hooks.PollDeferred
	if err := poll(); !errors.As(err, &wait) || reads != 1 {
		t.Fatal("quota did not defer the second read", err)
	}
	if after, err := w.events.Cursor(ctx, w.id); err != nil || after != before {
		t.Fatal("deferred poll moved cursor")
	}
	for _, tc := range []struct {
		reason, code string
		count        int
		revoked      bool
	}{
		{"not_in_channel", "slack_channel_unavailable", 1, false},
		{"channel_not_found", "slack_channel_unavailable", 1, false},
		{"missing_scope", "slack_missing_scope", 2, false},
		{"token_revoked", "reconnect_required", 3, true},
	} {
		w.advanceHistorySlot(t)
		body = fmt.Sprintf(`{"ok":false,"error":%q,"detail":"private-data"}`, tc.reason)
		var failure *engine.NodeError
		if err := poll(); !errors.As(err, &failure) || failure.Code != tc.code || !failure.Permanent {
			t.Fatalf("%s: %v", tc.reason, err)
		}
		run := w.latestRun(t, tc.count)
		if run.Status != "failed" || run.Nodes[0].Error == nil || run.Nodes[0].Error.Code != tc.code || run.Nodes[1].Status != "skipped" {
			t.Fatalf("unexpected failure history for %s", tc.reason)
		}
		var grants api.SubscriptionList
		w.request(t, http.MethodGet, "/subscriptions", "", http.StatusOK, &grants)
		if len(grants.Subscriptions) != 1 || (grants.Subscriptions[0].Status == api.ReconnectRequired) != tc.revoked {
			t.Fatalf("wrong connection status for %s", tc.reason)
		}
		if after, err := w.events.Cursor(ctx, w.id); err != nil || before != after {
			t.Fatal("failed poll moved cursor")
		}
		n := reads
		if err := poll(); err != nil || reads != n {
			t.Fatal("polled during cooldown")
		}
		if _, err := w.pool.Exec(ctx, `UPDATE hook_poll_backoff SET retry_at=clock_timestamp() WHERE workflow_id=$1`, w.id); err != nil {
			t.Fatal(err)
		}
	}
	if targets, err := w.events.PollTargets(ctx); err != nil || len(targets) != 0 {
		t.Fatal("revoked grant still scheduled")
	}
}

func TestSlackRateLimitDefersRiverJob(t *testing.T) {
	w := newSlackWorkflow(t)
	var reads atomic.Int32
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reads.Add(1)
		res := slackResponse(req, "")
		res.StatusCode = http.StatusTooManyRequests
		res.Header.Set("Retry-After", "125")
		return res, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	w.runUntil(t, ctx, "poll_trigger", river.EventKindJobSnoozed)
	var delayed bool
	err := w.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM river_job WHERE kind='poll_trigger'
     AND state='scheduled' AND scheduled_at>clock_timestamp()+interval '100 seconds')`).Scan(&delayed)
	if err != nil || !delayed || reads.Load() != 1 {
		t.Fatal("missing scheduled retry", err)
	}
	var list api.RunList
	w.request(t, http.MethodGet, "/workflows/"+w.id+"/runs", "", http.StatusOK, &list)
	if len(list.Runs) != 0 {
		t.Fatal("quota created a failed run")
	}
	if cursor, err := w.events.Cursor(ctx, w.id); err != nil || cursor != "" {
		t.Fatal("quota changed cursor", err)
	}
}
