package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

type harness struct {
	pool       *pgxpool.Pool
	client     *river.Client[pgx.Tx]
	events     <-chan *river.Event
	userID     string
	workflowID string
}

// newHarness saves the bug workflow, enabled, and starts a worker that sends
// its reactions to connector.
func newHarness(t *testing.T, connector engine.Connector) harness {
	t.Helper()
	h := newStoppedHarness(t)
	h.start(t, connector, worker.DefaultMaxWorkers)
	return h
}

// newStoppedHarness saves the bug workflow, enabled, with no worker running.
func newStoppedHarness(t *testing.T) harness {
	t.Helper()
	ctx := context.Background()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}

	h := harness{pool: pool}
	h.userID = h.scalar(t, `INSERT INTO users (email) VALUES ('ada@example.test') RETURNING id`)
	for _, service := range []string{"gmail", "github", "slack"} {
		if _, err := pool.Exec(ctx, `INSERT INTO connections (user_id, service) VALUES ($1, $2)`, h.userID, service); err != nil {
			t.Fatal(err)
		}
	}
	saved, problems, err := workflows.NewStore(pool, services).Create(ctx, h.userID, bugWorkflow())
	if err != nil || len(problems) > 0 {
		t.Fatalf("create workflow: %v %v", err, problems)
	}
	h.workflowID = saved.ID
	if _, err := pool.Exec(ctx, `UPDATE workflows SET enabled = true WHERE id = $1`, h.workflowID); err != nil {
		t.Fatal(err)
	}

	return h
}

// start runs a worker until the returned function, or the end of the test,
// stops it.
func (h *harness) start(t *testing.T, connector engine.Connector, maxWorkers int) func() {
	t.Helper()
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	h.client, err = worker.NewClient(h.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), [32]byte{1},
		func(context.Context, string, string, time.Time) error { return nil },
		engine.Config{Services: services, Connector: connector}, nil, maxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := h.client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobCancelled)
	h.events = events
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	client := h.client
	go func() { done <- worker.Run(runCtx, client) }()
	stop := sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("worker: %v", err)
		}
		unsubscribe()
	})
	t.Cleanup(stop)
	return stop
}

func (h harness) scalar(t *testing.T, query string, args ...any) string {
	t.Helper()
	var v string
	if err := h.pool.QueryRow(context.Background(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

// accept delivers a mail, as a hook does.
func (h harness) accept(t *testing.T, subject string) string {
	t.Helper()
	service, err := hooks.NewService(h.pool, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := service.Accept(context.Background(), h.workflowID, hooks.Occurrence{
		ExternalID: subject,
		Payload:    []byte(`{"subject":"` + subject + `","body":"The form does not answer."}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt.RunID
}

func (h harness) wait(t *testing.T, kind river.EventKind) {
	t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case event := <-h.events:
			if event.Job.Kind != "workflow_run" {
				continue
			}
			if event.Kind != kind {
				t.Fatalf("job event = %s, want %s", event.Kind, kind)
			}
			return
		case <-timeout:
			t.Fatalf("no %s event within 20s", kind)
		}
	}
}

func (h harness) run(t *testing.T, runID string) engine.Run {
	t.Helper()
	run, err := engine.NewHistory(h.pool).Get(context.Background(), h.userID, runID)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// traceOf lists the nodes of a stored run like memory.trace.
func traceOf(run engine.Run) string {
	m := memory{}
	for _, cp := range run.Nodes {
		m[cp.NodeID] = cp
	}
	return m.trace()
}

// A transient error after a completed reaction: River retries the job, which
// resumes at the failed node and does not create the issue again.
func TestWorkerRetriesFromTheCheckpoint(t *testing.T) {
	connector := newProvider()
	connector.fail["message.post"] = errors.New("timeout")
	h := newHarness(t, connector)
	runID := h.accept(t, "Bug on the sign-in page")

	h.wait(t, river.EventKindJobFailed)
	h.wait(t, river.EventKindJobCompleted)

	run := h.run(t, runID)
	t.Logf("run %s %s, %d effects performed:\n%s", run.ID, run.Status, len(connector.effects), traceOf(run))
	want := `mail succeeded 1
is_bug succeeded 1 then
issue succeeded 1
notify succeeded 2
ignored skipped 0`
	if run.Status != "succeeded" || traceOf(run) != want {
		t.Errorf("run %s:\n%s\nwant succeeded:\n%s", run.Status, traceOf(run), want)
	}
	var keys []string
	for _, effect := range connector.effects {
		keys = append(keys, effect.IdempotencyKey)
	}
	if !slices.Equal(keys, []string{runID + ":issue", runID + ":notify"}) {
		t.Errorf("effect keys = %q", keys)
	}
}

// A worker killed between two nodes leaves the run running with the
// checkpoints written so far. The redelivered job finishes it.
func TestWorkerResumesAnInterruptedRun(t *testing.T) {
	connector := newProvider()
	h := newHarness(t, connector)
	ctx := context.Background()

	// The state left behind, without a job so that the worker waits for it.
	eventID := h.scalar(t, `INSERT INTO hook_events (workflow_id, external_id, payload)
		VALUES ($1, 'interrupted', '{"subject":"Bug","body":"b"}') RETURNING id`, h.workflowID)
	runID := h.scalar(t, `INSERT INTO runs (workflow_id, event_id, status, started_at)
		VALUES ($1, $2, 'running', now()) RETURNING id`, h.workflowID, eventID)
	if _, err := h.pool.Exec(ctx, `INSERT INTO run_checkpoints (run_id, node_key, position, status, branch, output) VALUES
		($1, 'mail', 0, 'succeeded', NULL, '{"subject":"Bug","body":"b"}'),
		($1, 'is_bug', 1, 'succeeded', 'then', '{"branch":"then"}'),
		($1, 'issue', 2, 'succeeded', NULL, '{"url":"https://example.test/issues/7"}')`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO run_checkpoints (run_id, node_key, position, status, attempts)
		VALUES ($1, 'ignored', 4, 'skipped', 0)`, runID); err != nil {
		t.Fatal(err)
	}
	before := h.run(t, runID)
	t.Logf("interrupted run %s:\n%s", before.Status, traceOf(before))

	if _, err := h.client.Insert(ctx, engine.RunArgs{RunID: runID}, nil); err != nil {
		t.Fatal(err)
	}
	h.wait(t, river.EventKindJobCompleted)

	run := h.run(t, runID)
	t.Logf("resumed run %s, %d effect(s) performed:\n%s", run.Status, len(connector.effects), traceOf(run))
	if run.Status != "succeeded" {
		t.Errorf("status = %s", run.Status)
	}
	if got := messages(connector.effects); len(connector.effects) != 1 || !slices.Equal(got, []string{"New bug: https://example.test/issues/7"}) {
		t.Errorf("effects = %d, messages = %q; want only the message, with the stored link", len(connector.effects), got)
	}
}

// A permanent failure ends the run at once, without a retry.
func TestWorkerDoesNotRetryAPermanentFailure(t *testing.T) {
	connector := newProvider()
	connector.fail["issue.create"] = &engine.NodeError{Code: "reconnect_required", Message: "Reconnect GitHub", Permanent: true}
	h := newHarness(t, connector)
	runID := h.accept(t, "Bug")

	h.wait(t, river.EventKindJobCancelled)

	run := h.run(t, runID)
	want := `mail succeeded 1
is_bug succeeded 1 then
issue failed 1 reconnect_required
notify skipped 0
ignored skipped 0`
	if run.Status != "failed" || run.FinishedAt == nil || traceOf(run) != want {
		t.Errorf("run %s:\n%s\nwant failed:\n%s", run.Status, traceOf(run), want)
	}
	if got := h.scalar(t, `SELECT error FROM runs WHERE id = $1`, runID); got != "node issue: reconnect_required: Reconnect GitHub" {
		t.Errorf("run error = %q", got)
	}
}

// The last attempt marks the run failed.
func TestWorkerFailsTheRunAfterTheLastAttempt(t *testing.T) {
	connector := newProvider()
	connector.fail["issue.create"] = errors.New("timeout")
	h := newHarness(t, connector)
	ctx := context.Background()
	eventID := h.scalar(t, `INSERT INTO hook_events (workflow_id, external_id, payload)
		VALUES ($1, 'last', '{"subject":"Bug","body":"b"}') RETURNING id`, h.workflowID)
	runID := h.scalar(t, `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2) RETURNING id`, h.workflowID, eventID)

	if _, err := h.client.Insert(ctx, engine.RunArgs{RunID: runID}, &river.InsertOpts{MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	h.wait(t, river.EventKindJobFailed)

	if run := h.run(t, runID); run.Status != "failed" {
		t.Errorf("status = %s, want failed", run.Status)
	}
}

// An edit made while a run is going on changes neither what is left to run nor
// what its history lists.
func TestWorkerKeepsTheDefinitionOfTheRun(t *testing.T) {
	provider := newProvider()
	edit := func() {}
	h := newHarness(t, connectorFunc(func(ctx context.Context, r engine.Reaction) (map[string]any, error) {
		if r.Capability == "issue.create" {
			edit()
		}
		return provider.React(ctx, r)
	}))
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	edit = func() {
		edited := bugWorkflow()
		edited.Condition.Then[1].ID = "renamed"
		edited.Condition.Then[1].Parameters["message"] = "Edited"
		_, problems, err := workflows.NewStore(h.pool, services).Replace(context.Background(), h.userID, h.workflowID, edited)
		if err != nil || len(problems) > 0 {
			t.Errorf("edit workflow: %v %v", err, problems)
		}
	}
	runID := h.accept(t, "Bug")

	h.wait(t, river.EventKindJobCompleted)

	want := `mail succeeded 1
is_bug succeeded 1 then
issue succeeded 1
notify succeeded 1
ignored skipped 0`
	if got := traceOf(h.run(t, runID)); got != want {
		t.Errorf("trace:\n%s\nwant:\n%s", got, want)
	}
	if got := messages(provider.effects); !slices.Equal(got, []string{"New bug: https://example.test/issues/12"}) {
		t.Errorf("messages = %q", got)
	}
}

// The database writes 1e3 as 1000: the next node must read it that way on the
// first attempt too, as a resumed run would.
func TestWorkerReadsOutputsAsStored(t *testing.T) {
	connector := newProvider()
	connector.outputs["issue.create"] = map[string]any{"url": json.Number("1e3")}
	h := newHarness(t, connector)
	h.accept(t, "Bug")

	h.wait(t, river.EventKindJobCompleted)

	if got := messages(connector.effects); !slices.Equal(got, []string{"New bug: 1000"}) {
		t.Errorf("messages = %q", got)
	}
}

// The event is stored once, and the history still shows it as the outputs of
// the trigger.
func TestWorkerDoesNotCopyTheEvent(t *testing.T) {
	h := newHarness(t, newProvider())
	runID := h.accept(t, "Bug")

	h.wait(t, river.EventKindJobCompleted)

	if got := h.scalar(t, `SELECT output::text FROM run_checkpoints WHERE run_id = $1 AND node_key = 'mail'`, runID); got != "{}" {
		t.Errorf("stored output of the trigger = %s", got)
	}
	if got := h.run(t, runID).Nodes[0].Output["subject"]; got != "Bug" {
		t.Errorf("subject in the history = %v", got)
	}
}

// A connector that panics on the last attempt must not leave the run running.
func TestWorkerFailsTheRunOnAPanic(t *testing.T) {
	h := newHarness(t, connectorFunc(func(context.Context, engine.Reaction) (map[string]any, error) {
		panic("broken connector")
	}))
	eventID := h.scalar(t, `INSERT INTO hook_events (workflow_id, external_id, payload)
		VALUES ($1, 'panic', '{"subject":"Bug","body":"b"}') RETURNING id`, h.workflowID)
	runID := h.scalar(t, `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2) RETURNING id`, h.workflowID, eventID)

	if _, err := h.client.Insert(context.Background(), engine.RunArgs{RunID: runID}, &river.InsertOpts{MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	h.wait(t, river.EventKindJobFailed)

	if run := h.run(t, runID); run.Status != "failed" {
		t.Errorf("status = %s, want failed", run.Status)
	}
}
