package connectors_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/workflows"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDelegatedWorkflow(t *testing.T) {
	ownerURL, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ownerPool, err := database.Open(t.Context(), ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer ownerPool.Close()
	key := [32]byte{8}
	cfg := testRuntime(t, pool, key)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	events, err := hooks.NewService(pool, logger)
	if err != nil {
		t.Fatal(err)
	}
	worker := engine.NewRunWorker(pool, logger, cfg.Config)
	var owner string
	var githubStatus, gmailStatus, posts, checks, renewals int
	var retryAfter string
	var githubAccessOverride string
	var onGitHubPost func()
	githubStatus, gmailStatus = http.StatusCreated, http.StatusOK
	response := func(status int, body string) *http.Response {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
	}
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		target := req.Method + " " + req.URL.Scheme + "://" + req.URL.Host + req.URL.Path
		switch target {
		case "POST https://oauth2.googleapis.com/token":
			renewals++
			if req.PostFormValue("refresh_token") != "private-refresh-"+owner {
				t.Fatal("wrong refresh token")
			}
			return response(http.StatusOK, `{"access_token":"private-mail-`+owner+`","expires_in":3600}`), nil
		case "GET https://gmail.googleapis.com/gmail/v1/users/me/profile":
			checks++
			if req.Header.Get("Authorization") != "Bearer private-mail-"+owner {
				t.Fatal("wrong Gmail owner")
			}
			return response(gmailStatus, "{}"), nil
		case "POST https://api.github.com/repos/team/triage/issues":
			posts++
			expected := "private-github-" + owner
			if githubAccessOverride != "" {
				expected = githubAccessOverride
			}
			if req.Header.Get("Authorization") != "Bearer "+expected {
				t.Fatal("wrong GitHub owner")
			}
			var payload map[string]string
			if json.NewDecoder(req.Body).Decode(&payload) != nil || payload["title"] != "Bug report" || !strings.HasPrefix(payload["body"], "Mail excerpt\n\n<!-- AREA-Trace:") {
				t.Fatal("wrong issue input")
			}
			if onGitHubPost != nil {
				onGitHubPost()
			}
			res := response(githubStatus, `{"number":7,"title":"Bug report","html_url":"https://github.com/team/triage/issues/7","other":"private-data"}`)
			if githubStatus == http.StatusForbidden {
				res = response(githubStatus, `{"documentation_url":"https://docs.github.com/rest/using-the-rest-api/rate-limits-for-the-rest-api#about-secondary-rate-limits"}`)
				res.Header.Set("X-RateLimit-Remaining", "100")
				res.Header.Set("X-RateLimit-Reset", "2000000000")
			}
			if retryAfter != "" {
				res.Header.Set("Retry-After", retryAfter)
			}
			return res, nil
		default:
			t.Fatal("unexpected external request")
			return nil, nil
		}
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	create := func(name string) (string, connections.Authorization) {
		t.Helper()
		hash := sha256.Sum256([]byte(name))
		var auth connections.Authorization
		err := pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email) VALUES ($1) RETURNING id)
			INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$2,now()+interval '1 hour' FROM u RETURNING user_id,id`, name+"@example.test", hash[:]).Scan(&auth.UserID, &auth.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		for service, token := range map[string]*oauth2.Token{
			"gmail":  {AccessToken: "expired", RefreshToken: "private-refresh-" + name, Expiry: time.Now().Add(-time.Hour)},
			"github": {AccessToken: "private-github-" + name},
		} {
			if err := connections.StoreToken(ctx, pool, key, auth, service, token); err != nil {
				t.Fatal(err)
			}
		}
		saved, problems, err := workflows.NewStore(pool, cfg.Services).Create(ctx, auth.UserID, workflows.Definition{
			Name: "Triage", Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"},
			Reactions: []workflows.Node{{ID: "issue", Service: "github", Capability: "issue.create",
				Parameters: map[string]any{"repository": "team/triage", "title": "{{ mail.subject }}", "body": "{{ mail.body }}"}}},
		})
		if err != nil || len(problems) != 0 {
			t.Fatalf("workflow: %v %v", err, problems)
		}
		if _, err := pool.Exec(ctx, `UPDATE workflows SET enabled=true WHERE id=$1`, saved.ID); err != nil {
			t.Fatal(err)
		}
		return saved.ID, auth
	}
	first, alice := create("alice")
	second, bob := create("bob")
	accept := func(id, event string) string {
		t.Helper()
		o := hooks.Occurrence{ExternalID: event, Payload: []byte(`{"subject":"Bug report","body":"Mail excerpt"}`)}
		receipt, err := events.Accept(ctx, id, o)
		if err != nil || receipt.Duplicate {
			t.Fatalf("accept: %v", err)
		}
		if dup, err := events.Accept(ctx, id, o); err != nil || !dup.Duplicate {
			t.Fatal("redelivery not deduplicated")
		}
		return receipt.RunID
	}
	work := func(id string, attempt int) error {
		return worker.Work(ctx, &river.Job[engine.RunArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 4}, Args: engine.RunArgs{RunID: id}})
	}
	owner = "alice"
	id := accept(first, "one")
	if err := work(id, 1); err != nil {
		t.Fatal(err)
	}
	if err := work(id, 2); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := pool.QueryRow(ctx, `SELECT output::text FROM run_checkpoints WHERE run_id=$1 AND node_key='issue'`, id).Scan(&raw); err != nil || !strings.Contains(raw, "https://github.com/team/triage/issues/7") || strings.Contains(raw, "private-") {
		t.Fatal("wrong GitHub checkpoint")
	}
	if posts != 1 || checks != 1 || renewals != 1 {
		t.Fatal("unexpected calls on replay")
	}
	// Simulate redelivery in the gap between a successful POST and its checkpoint.
	_, err = cfg.Connector.React(ctx, engine.Reaction{UserID: alice.UserID, Service: "github", Capability: "issue.create", IdempotencyKey: id + ":issue", Parameters: map[string]any{"repository": "team/triage", "title": "Bug report"}})
	var failure *engine.NodeError
	if !errors.As(err, &failure) || failure.Code != "issue_outcome_unknown" || posts != 1 {
		t.Fatal("duplicate external write")
	}
	owner = "bob"
	id = accept(second, "one")
	githubStatus = http.StatusTooManyRequests
	retryAfter = "42"
	var snooze *river.JobSnoozeError
	if err := work(id, 1); !errors.As(err, &snooze) || snooze.Duration != 42*time.Second {
		t.Fatalf("expected provider delay, got %v", err)
	}
	githubStatus = http.StatusCreated
	retryAfter = ""
	if err := work(id, 2); err != nil || posts != 3 || checks != 2 || renewals != 2 {
		t.Fatalf("retry: %v", err)
	}
	githubStatus = http.StatusUnauthorized
	if work(accept(second, "two"), 1) == nil || work(accept(second, "three"), 1) == nil || posts != 4 {
		t.Fatal("rejected grant reused")
	}
	if _, err := connections.AccessToken(ctx, pool, key, bob.UserID, "github", nil); !errors.Is(err, connections.ErrReconnectRequired) {
		t.Fatal("GitHub rejection not persisted")
	}
	owner = "alice"
	if err := connections.RejectToken(ctx, pool, key, alice.UserID, "github", "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.AccessToken(ctx, pool, key, alice.UserID, "github", nil); err != nil {
		t.Fatal("unrelated connection invalidated")
	}
	githubStatus = http.StatusServiceUnavailable
	if work(accept(first, "uncertain"), 1) == nil || posts != 5 {
		t.Fatal("ambiguous response should stop the run")
	}
	githubStatus = http.StatusTooManyRequests
	retryAfter = "3601"
	limited := accept(first, "rate-limit-long")
	if err := work(limited, 1); err == nil {
		t.Fatal("expected permanent limit failure")
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM runs WHERE id=$1`, limited).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("long rate limit: status %q, err %v", status, err)
	}
	retryAfter = "30"
	cumulative := accept(first, "rate-limit-cumulative")
	if err := work(cumulative, 1); !errors.As(err, &snooze) || snooze.Duration != 30*time.Second {
		t.Fatalf("first rate limit: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE github_rate_limit_windows SET started_at=clock_timestamp()-interval '59 minutes'
		WHERE run_id=$1`, cumulative); err != nil {
		t.Fatal(err)
	}
	retryAfter = "120"
	if err := work(cumulative, 2); err == nil {
		t.Fatal("cumulative rate limit should fail")
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM runs WHERE id=$1`, cumulative).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("cumulative limit: status %q, err %v", status, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE github_rate_limit_windows SET started_at=clock_timestamp()-interval '2 hours' WHERE run_id=$1`, cumulative); err != nil {
		t.Fatal(err)
	}
	beforePosts := posts
	githubStatus = http.StatusCreated
	_, err = cfg.Connector.React(ctx, engine.Reaction{UserID: alice.UserID, Service: "github", Capability: "issue.create", IdempotencyKey: cumulative + ":issue", Parameters: map[string]any{"repository": "team/triage", "title": "Bug report"}})
	if !errors.As(err, &failure) || failure.Code != "rate_limit_timeout" || !failure.Permanent || posts != beforePosts {
		t.Fatalf("expired retry sent a request or returned wrong error: %v", err)
	}
	// A 401 for a token replaced while the request was in flight must not
	// invalidate the newer connection or leave the write reservation stuck.
	githubStatus, retryAfter = http.StatusUnauthorized, ""
	onGitHubPost = func() {
		onGitHubPost = nil
		githubAccessOverride = "private-github-alice-reconnected"
		if err := connections.StoreToken(ctx, pool, key, alice, "github", &oauth2.Token{AccessToken: githubAccessOverride}); err != nil {
			t.Fatal(err)
		}
	}
	reconnected := accept(first, "late-unauthorized")
	if err := work(reconnected, 1); err == nil {
		t.Fatal("expected a safe retry after the stale token was rejected")
	}
	githubStatus = http.StatusCreated
	if err := work(reconnected, 2); err != nil {
		t.Fatalf("retry after reconnection: %v", err)
	}
	// Simulate token storage becoming unreadable between authorization and
	// sending. No request reached GitHub, so the reservation must be released.
	_, err = ownerPool.Exec(ctx, `CREATE FUNCTION test_break_access() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.node_key = 'unavailable' THEN
				UPDATE connections SET token_ciphertext=decode('00', 'hex')
				WHERE service='github' AND user_id=(SELECT w.user_id FROM runs r JOIN workflows w ON w.id=r.workflow_id WHERE r.id=NEW.run_id);
			END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER test_break_access AFTER INSERT ON github_issue_attempts FOR EACH ROW EXECUTE FUNCTION test_break_access()`)
	if err != nil {
		t.Fatal(err)
	}
	beforePosts = posts
	_, err = cfg.Connector.React(ctx, engine.Reaction{UserID: alice.UserID, Service: "github", Capability: "issue.create", IdempotencyKey: reconnected + ":unavailable", Parameters: map[string]any{"repository": "team/triage", "title": "Bug report"}})
	if !errors.As(err, &failure) || failure.Code != "access_unavailable" || failure.Permanent || posts != beforePosts {
		t.Fatalf("pre-send access failure: %v", err)
	}
	var reserved bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM github_issue_attempts WHERE run_id=$1 AND node_key='unavailable')`, reconnected).Scan(&reserved); err != nil || reserved {
		t.Fatalf("pre-send reservation retained: %v", err)
	}
	if err := connections.StoreToken(ctx, pool, key, alice, "github", &oauth2.Token{AccessToken: githubAccessOverride}); err != nil {
		t.Fatal(err)
	}
	if _, err := ownerPool.Exec(ctx, `DROP TRIGGER test_break_access ON github_issue_attempts`); err != nil {
		t.Fatal(err)
	}
	_, err = cfg.Connector.React(ctx, engine.Reaction{UserID: alice.UserID, Service: "github", Capability: "issue.create", IdempotencyKey: reconnected + ":unavailable", Parameters: map[string]any{"repository": "team/triage", "title": "Bug report", "body": "Mail excerpt"}})
	if err != nil || posts != beforePosts+1 {
		t.Fatalf("retry after pre-send failure: %v", err)
	}
	t.Run("secondary limit permits retry", func(t *testing.T) {
		githubStatus = http.StatusForbidden
		run := accept(first, "secondary-limit")
		before := posts
		if err := work(run, 1); !errors.As(err, &snooze) || snooze.Duration != time.Minute {
			t.Fatalf("secondary limit: %v", err)
		}
		githubStatus = http.StatusCreated
		if err := work(run, 2); err != nil || posts != before+2 {
			t.Fatalf("retry after secondary limit: %v, posts %d", err, posts-before)
		}
	})
	t.Run("accepted write stays reserved", func(t *testing.T) {
		step := engine.Reaction{UserID: alice.UserID, Service: "github", Capability: "issue.create",
			IdempotencyKey: reconnected + ":accepted",
			Parameters:     map[string]any{"repository": "team/triage", "title": "Bug report", "body": "Mail excerpt"}}
		before := posts
		for _, status := range []int{http.StatusAccepted, http.StatusCreated} {
			githubStatus = status
			_, err := cfg.Connector.React(ctx, step)
			var f *engine.NodeError
			if !errors.As(err, &f) || f.Code != "issue_outcome_unknown" || !f.Permanent || posts != before+1 {
				t.Fatalf("expected one ambiguous write, got %v, posts %d", err, posts-before)
			}
		}
	})
	githubStatus = http.StatusCreated
	beforePosts = posts
	gmailStatus = http.StatusUnauthorized
	if work(accept(first, "two"), 1) == nil || posts != beforePosts {
		t.Fatal("reaction ran after mailbox access was rejected")
	}
	var leaked bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM river_job WHERE args::text LIKE '%private-%')`).Scan(&leaked); err != nil || leaked || strings.Contains(logs.String(), "private-") {
		t.Fatal("check queue and log redaction")
	}
}

func testRuntime(t *testing.T, pool *pgxpool.Pool, key [32]byte) connectors.Runtime {
	t.Helper()
	config := map[string]string{
		"AREA_OAUTH_TOKEN_KEY":  base64.StdEncoding.EncodeToString(key[:]),
		"AREA_OAUTH_STATE_KEY":  base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"AREA_OAUTH_RETURN_URL": "http://localhost/services",
	}
	for _, app := range []string{"AREA_GOOGLE", "AREA_GITHUB", "AREA_SLACK"} {
		config[app+"_CLIENT_ID"] = "client"
		config[app+"_CLIENT_SECRET"] = "test-secret"
		config[app+"_REDIRECT_URL"] = "http://localhost/callback"
	}
	cfg, err := connectors.WorkflowConfig(pool, func(k string) string { return config[k] })
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
