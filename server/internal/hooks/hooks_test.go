package hooks_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
)

// These tests need AREA_TEST_DATABASE_URL (see package dbtest).

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type env struct {
	runtimeURL string
	owner, app *pgxpool.Pool
}

func newEnv(t *testing.T) env {
	t.Helper()
	ownerURL, runtimeURL := dbtest.New(t)
	return env{runtimeURL: runtimeURL, owner: open(t, ownerURL), app: open(t, runtimeURL)}
}

func open(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func service(t *testing.T, pool *pgxpool.Pool) *hooks.Service {
	t.Helper()
	s, err := hooks.NewService(pool, quiet)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func scalar[T any](t *testing.T, pool *pgxpool.Pool, query string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

func mustExec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func enabledWorkflow(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	userID := scalar[string](t, pool,
		`INSERT INTO users (email) VALUES (uuidv7()::text || '@example.test') RETURNING id`)
	workflowID := scalar[string](t, pool,
		`INSERT INTO workflows (user_id, name, enabled) VALUES ($1, 'w', true) RETURNING id`, userID)
	// A trigger alone: the runs have no effect to perform.
	mustExec(t, pool, `INSERT INTO nodes (workflow_id, key, kind, service, type)
		VALUES ($1, 'opened', 'trigger', 'github', 'issue.opened')`, workflowID)
	return workflowID
}

func occurrence(id string) hooks.Occurrence {
	return hooks.Occurrence{ExternalID: id, Payload: json.RawMessage(`{"title":"hi"}`)}
}

// wantStored checks that events, runs and run jobs go together: there are n of
// each.
func wantStored(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	for what, query := range map[string]string{
		"events": `SELECT count(*) FROM hook_events`,
		"runs":   `SELECT count(*) FROM runs`,
		"jobs": `SELECT count(*) FROM river_job j JOIN runs r ON j.args ->> 'run_id' = r.id::text
		         WHERE j.kind = 'workflow_run'`,
		"all jobs": `SELECT count(*) FROM river_job`,
	} {
		if got := scalar[int](t, pool, query); got != n {
			t.Errorf("%d %s, want %d", got, what, n)
		}
	}
}

func TestDuplicateDeliveryAndRestartCreateOneRun(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	workflowID := enabledWorkflow(t, e.app)

	pool := open(t, e.runtimeURL)
	first, err := service(t, pool).Accept(ctx, workflowID, occurrence("issue-42"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Duplicate || first.EventID == "" || first.RunID == "" {
		t.Fatalf("first delivery: %+v", first)
	}
	again, err := service(t, pool).Accept(ctx, workflowID, occurrence("issue-42"))
	if err != nil || !again.Duplicate {
		t.Fatalf("second delivery: %+v, %v; want a duplicate", again, err)
	}

	// The hook process restarts: new connections, new service.
	pool.Close()
	after, err := service(t, open(t, e.runtimeURL)).Accept(ctx, workflowID, occurrence("issue-42"))
	if err != nil || !after.Duplicate {
		t.Fatalf("delivery after restart: %+v, %v; want a duplicate", after, err)
	}
	wantStored(t, e.app, 1)

	// The job carries the run identifier and nothing else.
	args := scalar[string](t, e.app, `SELECT args::text FROM river_job`)
	if want := `{"run_id": "` + first.RunID + `"}`; args != want {
		t.Errorf("job args = %s, want %s", args, want)
	}

	// The same occurrence is another event for another workflow.
	other, err := service(t, e.app).Accept(ctx, enabledWorkflow(t, e.app), occurrence("issue-42"))
	if err != nil || other.Duplicate {
		t.Fatalf("other workflow: %+v, %v", other, err)
	}
	wantStored(t, e.app, 2)
}

func TestConcurrentDeliveriesCreateOneRun(t *testing.T) {
	e := newEnv(t)
	workflowID := enabledWorkflow(t, e.app)
	s := service(t, e.app)

	const deliveries = 16
	var wg sync.WaitGroup
	receipts := make(chan hooks.Receipt, deliveries)
	start := make(chan struct{})
	for range deliveries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, err := s.Accept(context.Background(), workflowID, occurrence("issue-42"))
			if err != nil {
				t.Errorf("Accept: %v", err)
				return
			}
			receipts <- r
		}()
	}
	close(start)
	wg.Wait()
	close(receipts)

	created := 0
	for r := range receipts {
		if !r.Duplicate {
			created++
		}
	}
	if created != 1 {
		t.Errorf("%d deliveries created a run, want 1", created)
	}
	wantStored(t, e.app, 1)
}

func TestFailedTransactionLeavesNothing(t *testing.T) {
	// Each case breaks one step, then repairs it.
	cases := []struct{ name, breakIt, repair string }{
		{
			name:    "the job insert fails",
			breakIt: `ALTER TABLE river_job ADD CONSTRAINT forced CHECK (kind <> 'workflow_run') NOT VALID`,
			repair:  `ALTER TABLE river_job DROP CONSTRAINT forced`,
		},
		{
			name: "the commit fails",
			breakIt: `
				CREATE FUNCTION forced() RETURNS trigger LANGUAGE plpgsql
					AS 'BEGIN RAISE EXCEPTION ''forced''; END';
				CREATE CONSTRAINT TRIGGER forced AFTER INSERT ON runs
					DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION forced()`,
			repair: `DROP TRIGGER forced ON runs`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			workflowID := enabledWorkflow(t, e.app)
			s := service(t, e.app)

			mustExec(t, e.owner, c.breakIt)
			if _, err := s.AcceptPoll(ctx, workflowID, "", "page-2", []hooks.Occurrence{occurrence("issue-42")}); err == nil {
				t.Fatal("AcceptPoll acknowledged a failed transaction")
			}
			wantStored(t, e.app, 0)
			if cursor, err := s.Cursor(ctx, workflowID); err != nil || cursor != "" {
				t.Errorf("cursor = %q, %v; want it unmoved", cursor, err)
			}

			// The provider delivers again, and it works.
			mustExec(t, e.owner, c.repair)
			if _, err := s.Accept(ctx, workflowID, occurrence("issue-42")); err != nil {
				t.Fatalf("redelivery: %v", err)
			}
			wantStored(t, e.app, 1)
		})
	}
}

func TestPollingCursor(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	workflowID := enabledWorkflow(t, e.app)
	s := service(t, e.app)

	wantCursor := func(want string) {
		t.Helper()
		got, err := service(t, open(t, e.runtimeURL)).Cursor(ctx, workflowID)
		if err != nil || got != want {
			t.Errorf("cursor = %q, %v; want %q", got, err, want)
		}
	}
	wantCursor("")

	if _, err := s.AcceptPoll(ctx, workflowID, "", "c1", []hooks.Occurrence{occurrence("a"), occurrence("b")}); err != nil {
		t.Fatal(err)
	}
	wantCursor("c1")

	// Overlapping pages repeat an occurrence.
	receipts, err := s.AcceptPoll(ctx, workflowID, "c1", "c2", []hooks.Occurrence{occurrence("b"), occurrence("c")})
	if err != nil {
		t.Fatal(err)
	}
	if !receipts[0].Duplicate || receipts[1].Duplicate {
		t.Errorf("receipts = %+v, want the first only to be a duplicate", receipts)
	}
	wantCursor("c2")

	// A poll without news still moves on.
	if _, err := s.AcceptPoll(ctx, workflowID, "c2", "c3", nil); err != nil {
		t.Fatal(err)
	}
	wantCursor("c3")

	// A slow poller that started from c1 stores nothing.
	_, err = s.AcceptPoll(ctx, workflowID, "c1", "c2", []hooks.Occurrence{occurrence("d")})
	if !errors.Is(err, hooks.ErrStaleCursor) {
		t.Errorf("stale poll: %v, want ErrStaleCursor", err)
	}
	wantCursor("c3")
	wantStored(t, e.app, 3)
}

func TestRejectedOccurrencesStoreNothing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	workflowID := enabledWorkflow(t, e.app)
	disabled := enabledWorkflow(t, e.app)
	mustExec(t, e.app, `UPDATE workflows SET enabled = false WHERE id = $1`, disabled)
	s := service(t, e.app)

	cases := []struct {
		name     string
		workflow string
		o        hooks.Occurrence
		want     error
	}{
		{"disabled workflow", disabled, occurrence("a"), hooks.ErrWorkflowInactive},
		{"unknown workflow", "019a0000-0000-7000-8000-000000000000", occurrence("a"), hooks.ErrWorkflowInactive},
		{"blank identifier", workflowID, occurrence("  "), hooks.ErrInvalidOccurrence},
		{"array payload", workflowID, hooks.Occurrence{ExternalID: "a", Payload: json.RawMessage(`[1]`)}, hooks.ErrInvalidOccurrence},
		{"null payload", workflowID, hooks.Occurrence{ExternalID: "a", Payload: json.RawMessage(`null`)}, hooks.ErrInvalidOccurrence},
		{"NUL in the identifier", workflowID, occurrence("a\x00"), hooks.ErrInvalidOccurrence},
		{"broken payload", workflowID, hooks.Occurrence{ExternalID: "a", Payload: json.RawMessage(`{`)}, hooks.ErrInvalidOccurrence},
	}
	for _, c := range cases {
		if _, err := s.Accept(ctx, c.workflow, c.o); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if _, err := s.AcceptPoll(ctx, workflowID, "", "", nil); !errors.Is(err, hooks.ErrInvalidOccurrence) {
		t.Errorf("empty cursor: %v, want ErrInvalidOccurrence", err)
	}
	wantStored(t, e.app, 0)
}

// A character jsonb refuses must not block the poll that carries it.
func TestUnstorableCharactersDoNotBlockThePoll(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	workflowID := enabledWorkflow(t, e.app)
	s := service(t, e.app)

	payload := "{\"k\\u0000\":[\"a\\u0000b\"],\"lone\":\"\\ud800\",\"raw\":\"\xff\",\"big\":9007199254740993}"
	poll := []hooks.Occurrence{{ExternalID: "a", Payload: json.RawMessage(payload)}, occurrence("b")}
	if _, err := s.AcceptPoll(ctx, workflowID, "", "c1", poll); err != nil {
		t.Fatal(err)
	}
	wantStored(t, e.app, 2)

	ok := scalar[bool](t, e.app, `
		SELECT payload = '{"k":["ab"],"lone":"\uFFFD","raw":"\uFFFD","big":9007199254740993}'::jsonb
		FROM hook_events WHERE external_id = 'a'`)
	if !ok {
		t.Errorf("stored payload = %s", scalar[string](t, e.app, `SELECT payload::text FROM hook_events WHERE external_id = 'a'`))
	}
}

// Occurrences accepted while no worker runs wait in the queue, and the next
// worker consumes them.
func TestRunsQueuedWhileTheWorkerIsDownAreConsumed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	workflowID := enabledWorkflow(t, e.app)

	startWorker := func() (<-chan *river.Event, func()) {
		t.Helper()
		client, err := worker.NewClient(open(t, e.runtimeURL), quiet, [32]byte{1}, func(context.Context, string, string, time.Time) error { return nil }, engine.Config{}, nil, worker.DefaultMaxWorkers)
		if err != nil {
			t.Fatal(err)
		}
		completed, unsubscribe := client.Subscribe(river.EventKindJobCompleted)
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- worker.Run(runCtx, client) }()
		return completed, func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("worker: %v", err)
			}
			unsubscribe()
		}
	}

	// A first worker starts and stops, as before an outage.
	_, stop := startWorker()
	stop()

	s := service(t, e.app)
	runs := map[string]bool{}
	for _, id := range []string{"a", "b", "a"} {
		r, err := s.Accept(ctx, workflowID, occurrence(id))
		if err != nil {
			t.Fatal(err)
		}
		if !r.Duplicate {
			runs[r.RunID] = true
		}
	}
	if n := scalar[int](t, e.app, `SELECT count(*) FROM runs WHERE status = 'queued'`); n != 2 {
		t.Fatalf("%d queued runs while the worker is down, want 2", n)
	}
	// Disabling does not drop what was already accepted.
	mustExec(t, e.app, `UPDATE workflows SET enabled = false WHERE id = $1`, workflowID)

	completed, stop := startWorker()
	defer stop()
	remaining := len(runs)
	timeout := time.After(15 * time.Second)
	for remaining > 0 {
		select {
		case event := <-completed:
			if event.Job.Kind == "workflow_run" {
				remaining--
			}
		case <-timeout:
			t.Fatal("queued jobs were not worked within 15s")
		}
	}

	succeeded := scalar[int](t, e.app, `
		SELECT count(*) FROM runs
		WHERE status = 'succeeded' AND started_at IS NOT NULL AND finished_at IS NOT NULL`)
	done := scalar[int](t, e.app, `SELECT count(*) FROM river_job WHERE state = 'completed' AND kind = 'workflow_run'`)
	events := scalar[int](t, e.app, `SELECT count(DISTINCT id) FROM hook_events`)
	t.Logf("distinct events=%d committed runs=%d completed jobs=%d succeeded runs=%d",
		events, len(runs), done, succeeded)
	if events != 2 || done != 2 || succeeded != 2 {
		t.Errorf("events, jobs and runs do not reconcile")
	}
}

func TestPollFailureHistory(t *testing.T) {
	e := newEnv(t)
	id := enabledWorkflow(t, e.app)
	mustExec(t, e.app, `UPDATE nodes SET params='{"repository":"org/project"}' WHERE workflow_id=$1`, id)
	owner := scalar[string](t, e.app, `INSERT INTO connections(user_id,service,token_ciphertext) SELECT user_id,'github','x' FROM workflows WHERE id=$1 RETURNING user_id`, id)
	var failure error = &engine.NodeError{Code: "denied", Message: "Access denied", Permanent: true}
	pollers := hooks.Pollers{{Service: "github", Capability: "issue.opened"}: func(_ context.Context, req hooks.PollRequest) (hooks.Page, error) {
		if req.Parameters["repository"] != "org/project" {
			t.Fatal(req)
		}
		return hooks.Page{Next: "sync"}, failure
	}}
	poll := func() {
		_, err := service(t, e.app).Poll(t.Context(), id, pollers)
		if !errors.Is(err, failure) {
			t.Fatalf("poll: %v", err)
		}
	}
	poll()
	mustExec(t, e.app, `UPDATE hook_poll_backoff SET retry_at=clock_timestamp()-interval '1 second'`)
	poll()
	run := scalar[string](t, e.app, "SELECT id FROM runs")
	history, err := engine.NewHistory(e.app).Get(t.Context(), owner, run)
	if err != nil || history.Status != "failed" || len(history.Nodes) != 1 || history.Nodes[0].Error.Code != "denied" {
		t.Fatal(history, err)
	}
	if scalar[int](t, e.app, "SELECT count(*) FROM river_job") != 0 || scalar[int](t, e.app, "SELECT count(*) FROM hook_cursors") != 0 {
		t.Fatal("failure scheduled work or moved cursor")
	}
	saved := failure
	failure = nil
	mustExec(t, e.app, `UPDATE hook_poll_backoff SET retry_at=clock_timestamp()-interval '1 second'`)
	poll()
	failure = saved
	poll()
	if scalar[int](t, e.app, "SELECT count(*) FROM runs") != 2 {
		t.Fatal("expected one failure per incident")
	}
}

func TestPollFailureConcurrency(t *testing.T) {
	for _, scenario := range []string{"duplicate", "disabled", "reconnected", "cursor advanced", "checkpoint rollback"} {
		t.Run(scenario, func(t *testing.T) {
			e := newEnv(t)
			id := enabledWorkflow(t, e.app)
			mustExec(t, e.app, `INSERT INTO connections(user_id,service,token_ciphertext) SELECT user_id,'github','x' FROM workflows WHERE id=$1`, id)
			s := service(t, e.app)
			entered := make(chan struct{}, 2)
			release := make(chan struct{})
			failure := &engine.NodeError{Code: "denied", Message: "Access denied", Permanent: true}
			pollers := hooks.Pollers{{Service: "github", Capability: "issue.opened"}: func(context.Context, hooks.PollRequest) (hooks.Page, error) {
				entered <- struct{}{}
				<-release
				return hooks.Page{}, failure
			}}
			results := make(chan error, 2)
			run := func() { _, err := s.Poll(context.Background(), id, pollers); results <- err }
			go run()
			<-entered
			if scenario == "duplicate" {
				go run()
				<-entered
			}
			switch scenario {
			case "disabled":
				mustExec(t, e.app, `UPDATE workflows SET enabled=false WHERE id=$1`, id)
			case "reconnected":
				mustExec(t, e.app, `UPDATE connections SET granted_at=clock_timestamp()+interval '1 second'`)
			case "cursor advanced":
				_, err := s.AcceptPoll(context.Background(), id, "", "new", nil)
				if err != nil {
					t.Fatal(err)
				}
			case "checkpoint rollback":
				mustExec(t, e.owner, `CREATE FUNCTION reject_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected checkpoint failure'; END $$`)
				mustExec(t, e.owner, `CREATE TRIGGER reject_checkpoint BEFORE INSERT ON run_checkpoints FOR EACH ROW EXECUTE FUNCTION reject_checkpoint()`)
			}
			close(release)
			count := 1
			if scenario == "duplicate" {
				count = 2
			}
			for i := 0; i < count; i++ {
				err := <-results
				if scenario == "checkpoint rollback" {
					if err == nil || errors.Is(err, failure) {
						t.Fatalf("expected database failure, got %v", err)
					}
				} else if !errors.Is(err, failure) {
					t.Fatalf("poll: %v", err)
				}
			}
			expected := 0
			if scenario == "duplicate" {
				expected = 1
			}
			for _, table := range []string{"hook_events", "runs", "run_checkpoints", "hook_poll_backoff"} {
				if n := scalar[int](t, e.app, "SELECT count(*) FROM "+table); n != expected {
					t.Errorf("%s: got %d, want %d", table, n, expected)
				}
			}
			if n := scalar[int](t, e.app, `SELECT count(*) FROM river_job`); n != 0 {
				t.Errorf("unexpected jobs: %d", n)
			}
		})
	}
}

func TestPermanentPollBackoff(t *testing.T) {
	e := newEnv(t)
	id := enabledWorkflow(t, e.app)
	mustExec(t, e.app, `INSERT INTO connections(user_id,service,token_ciphertext) SELECT user_id,'github','x' FROM workflows WHERE id=$1`, id)
	s := service(t, e.app)
	calls := 0
	fail := true
	pollers := hooks.Pollers{{Service: "github", Capability: "issue.opened"}: func(context.Context, hooks.PollRequest) (hooks.Page, error) {
		calls++
		if fail {
			return hooks.Page{}, &engine.NodeError{Code: "denied", Message: "Access denied", Permanent: true}
		}
		return hooks.Page{Next: "success"}, nil
	}}
	poll := func() { _, _ = s.Poll(context.Background(), id, pollers) }
	poll()
	targets, err := s.PollTargets(context.Background())
	if err != nil || len(targets) != 0 {
		t.Fatalf("cooldown targets: %v %v", targets, err)
	}
	poll()
	if calls != 1 {
		t.Fatalf("provider called during cooldown: %d", calls)
	}
	for want := 2; want <= 8; want++ {
		mustExec(t, e.app, `UPDATE hook_poll_backoff SET retry_at=clock_timestamp()-interval '1 second'`)
		poll()
		attempts := scalar[int](t, e.app, `SELECT failures FROM hook_poll_backoff`)
		expected := want
		if expected > 7 {
			expected = 7
		}
		if attempts != expected {
			t.Fatalf("attempts=%d, want %d", attempts, expected)
		}
		minutes := scalar[float64](t, e.app, `SELECT extract(epoch from (retry_at-clock_timestamp()))/60 FROM hook_poll_backoff`)
		expectedMinutes := float64(int(2) << (expected - 1))
		if minutes < expectedMinutes-0.1 || minutes > expectedMinutes {
			t.Fatalf("retry delay=%f, want %f minutes", minutes, expectedMinutes)
		}
	}
	// New consent is immediately eligible and starts a fresh backoff.
	mustExec(t, e.app, `UPDATE connections SET granted_at=clock_timestamp()+interval '1 second'`)
	targets, err = s.PollTargets(context.Background())
	if err != nil || len(targets) != 1 {
		t.Fatalf("renewal targets: %v %v", targets, err)
	}
	poll()
	if n := scalar[int](t, e.app, `SELECT failures FROM hook_poll_backoff`); n != 1 {
		t.Fatalf("renewal failures=%d", n)
	}
	// Replacing a trigger (as workflow edits do) also makes it eligible.
	mustExec(t, e.app, `UPDATE nodes SET id=uuidv7() WHERE workflow_id=$1`, id)
	targets, err = s.PollTargets(context.Background())
	if err != nil || len(targets) != 1 {
		t.Fatalf("edit targets: %v %v", targets, err)
	}
	fail = false
	poll()
	if n := scalar[int](t, e.app, `SELECT count(*) FROM hook_poll_backoff`); n != 0 {
		t.Fatalf("success retained backoff: %d", n)
	}
}
