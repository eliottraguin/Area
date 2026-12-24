package connectors_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// An older read grant can pass the trigger and still lack send access. A
// revoked grant must also change the subscription, and the same workflow
// must work after reconnecting without replaying either failed message.
func TestGmailReplyRevocation(t *testing.T) {
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var auth connections.Authorization
	err = pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('support@example.test') RETURNING id)
		INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`,
		make([]byte, 32)).Scan(&auth.UserID, &auth.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	key := [32]byte{9}
	cfg := testRuntime(t, pool, key)
	logger := slog.New(slog.DiscardHandler)
	events, err := hooks.NewService(pool, logger)
	if err != nil {
		t.Fatal(err)
	}
	connect := func(token string) {
		t.Helper()
		grant := &oauth2.Token{AccessToken: token, RefreshToken: "private-refresh"}
		if err := connections.StoreToken(t.Context(), pool, key, auth, "gmail", grant); err != nil {
			t.Fatal(err)
		}
	}
	connect("readonly")
	store := workflows.NewStore(pool, cfg.Services)
	saved, problems, err := store.Create(t.Context(), auth.UserID, workflows.Definition{
		Name: "Acknowledge", Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"},
		Reactions: []workflows.Node{{ID: "reply", Service: "gmail", Capability: "mail.response",
			Parameters: map[string]any{"message_id": "{{ mail.message_id }}", "body": "Received"}}},
	})
	if err != nil || len(problems) > 0 {
		t.Fatalf("create: %v %v", err, problems)
	}
	if _, problems, err := store.SetEnabled(t.Context(), auth.UserID, saved.ID, true); err != nil || len(problems) > 0 {
		t.Fatalf("enable: %v %v", err, problems)
	}

	var sends, refreshes int
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		reply := func(status int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		switch req.Method + " " + req.URL.Host + req.URL.Path {
		case "GET gmail.googleapis.com/gmail/v1/users/me/profile":
			return reply(http.StatusOK, `{"historyId":"100"}`)
		case "GET gmail.googleapis.com/gmail/v1/users/me/messages/a1":
			return reply(http.StatusOK, `{"id":"a1","threadId":"t","payload":{"headers":[
				{"name":"From","value":"user@example.test"},{"name":"Message-ID","value":"<parent@example.test>"}]}}`)
		case "POST gmail.googleapis.com/gmail/v1/users/me/messages/send":
			sends++
			switch req.Header.Get("Authorization") {
			case "Bearer readonly":
				return reply(http.StatusForbidden, `{"error":{"code":403,"message":"private-mail","details":[{"reason":"ACCESS_TOKEN_SCOPE_INSUFFICIENT"}]}}`)
			case "Bearer revoked":
				return reply(http.StatusUnauthorized, `{}`)
			case "Bearer renewed":
				return reply(http.StatusOK, `{"id":"reply","threadId":"t"}`)
			}
		case "POST oauth2.googleapis.com/token":
			refreshes++
			return reply(http.StatusBadRequest, `{"error":"invalid_grant","error_description":"private-refresh"}`)
		}
		return nil, fmt.Errorf("unexpected request to %s", req.URL.Host)
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	worker := engine.NewRunWorker(pool, logger, cfg.Config)
	run := func(event, status string, reconnect bool) {
		t.Helper()
		receipt, err := events.Accept(ctx, saved.ID, hooks.Occurrence{ExternalID: event, Payload: []byte(`{"message_id":"a1"}`)})
		if err != nil || receipt.Duplicate {
			t.Fatalf("accept: %v", err)
		}
		job := &river.Job[engine.RunArgs]{JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 4}, Args: engine.RunArgs{RunID: receipt.RunID}}
		if err := worker.Work(ctx, job); (err == nil) != (status == "succeeded") {
			t.Fatalf("run %s: %v", event, err)
		}
		var actual, code, message string
		var required bool
		err = pool.QueryRow(ctx, `SELECT r.status, COALESCE(cp.error_code,''), COALESCE(cp.error,''), c.reconnect_required
			FROM runs r JOIN run_checkpoints cp ON cp.run_id=r.id
			JOIN connections c ON c.user_id=$2 AND c.service='gmail'
			WHERE r.id=$1 AND cp.node_key='reply'`, receipt.RunID, auth.UserID).Scan(&actual, &code, &message, &required)
		if err != nil || actual != status || required != reconnect {
			t.Fatalf("run %s: status=%q reconnect=%t err=%v", event, actual, required, err)
		}
		if status == "failed" && (code != "reconnect_required" || !strings.Contains(message, "Reconnect") || strings.Contains(message, "private-")) {
			t.Fatalf("missing or unsafe failure for %s: %s", event, code)
		}
		if err := worker.Work(ctx, job); err != nil {
			t.Fatalf("replayed completed job: %v", err)
		}
	}

	run("first", "failed", false)
	connect("revoked")
	run("second", "failed", true)
	connect("renewed")
	run("third", "succeeded", false)
	if sends != 3 || refreshes != 1 {
		t.Fatalf("sends=%d refreshes=%d", sends, refreshes)
	}
}
