package engine_test

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/worker"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

const batch = 10

// submit accepts one mail per run, each matching the bug condition.
func (h harness) submit(t *testing.T, n int) []string {
	t.Helper()
	var ids []string
	for i := range n {
		ids = append(ids, h.accept(t, fmt.Sprintf("Bug %d", i)))
	}
	slices.Sort(ids)
	return ids
}

// runIDs lists the runs in a status, sorted.
func (h harness) runIDs(t *testing.T, status string) []string {
	t.Helper()
	var ids []string
	if err := h.pool.QueryRow(context.Background(),
		`SELECT coalesce(array_agg(id::text ORDER BY id::text), '{}') FROM runs WHERE status = $1`, status).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	return ids
}

// reconcile waits until every accepted run has succeeded.
func (h harness) reconcile(t *testing.T, accepted []string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		succeeded := h.runIDs(t, "succeeded")
		if slices.Equal(succeeded, accepted) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("after %s, succeeded runs = %q, accepted = %q", within, succeeded, accepted)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// recorder counts the effects performed, from concurrent runs.
type recorder struct {
	mu      sync.Mutex
	effects map[string]int
	// running is the number of calls in progress, peak its highest value.
	running, peak int
}

// connector answers after delay. A call that block selects instead waits for
// its context to end, then fails without an effect.
func (r *recorder) connector(delay time.Duration, block func(engine.Reaction) bool) engine.Connector {
	return connectorFunc(func(ctx context.Context, reaction engine.Reaction) (map[string]any, error) {
		r.mu.Lock()
		r.running++
		r.peak = max(r.peak, r.running)
		r.mu.Unlock()
		defer func() {
			r.mu.Lock()
			r.running--
			r.mu.Unlock()
		}()

		if block != nil && block(reaction) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}

		r.mu.Lock()
		defer r.mu.Unlock()
		if r.effects == nil {
			r.effects = map[string]int{}
		}
		r.effects[reaction.IdempotencyKey]++
		return map[string]any{"url": "https://example.test/issues/1", "number": 1, "title": "Bug"}, nil
	})
}

func (r *recorder) inProgress() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// onceEach checks that each run performed its two reactions exactly once.
func (r *recorder) onceEach(t *testing.T, runIDs []string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	want := map[string]int{}
	for _, id := range runIDs {
		want[id+":issue"], want[id+":notify"] = 1, 1
	}
	if !maps.Equal(r.effects, want) {
		t.Errorf("effects = %v, want each once: %v", r.effects, want)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Events are accepted while the worker is stopped, and their runs wait in the
// queue until it comes back.
func TestRunsAcceptedWhileTheWorkerIsStopped(t *testing.T) {
	h := newStoppedHarness(t)
	effects := &recorder{}
	h.start(t, effects.connector(0, nil), worker.DefaultMaxWorkers)()

	accepted := h.submit(t, batch)

	if queued := h.runIDs(t, "queued"); !slices.Equal(queued, accepted) {
		t.Fatalf("queued runs = %q, accepted = %q", queued, accepted)
	}
	if got := h.scalar(t, `SELECT count(*)::text FROM river_job WHERE kind = 'workflow_run' AND state = 'available'`); got != "10" {
		t.Fatalf("available jobs = %s, want 10", got)
	}
	effects.onceEach(t, nil)

	h.start(t, effects.connector(0, nil), worker.DefaultMaxWorkers)

	h.reconcile(t, accepted, 20*time.Second)
	effects.onceEach(t, accepted)
}

// A stopping worker cancels the reactions still running after its grace
// period. The next worker resumes those runs after their last checkpoint.
func TestRunsInterruptedByAWorkerShutdown(t *testing.T) {
	h := newStoppedHarness(t)
	effects := &recorder{}
	isMessage := func(r engine.Reaction) bool { return r.Capability == "message.post" }
	stop := h.start(t, effects.connector(0, isMessage), 2)
	accepted := h.submit(t, batch)
	eventually(t, "two blocked reactions", func() bool { return effects.inProgress() == 2 })

	stop()

	if succeeded := h.runIDs(t, "succeeded"); len(succeeded) != 0 {
		t.Fatalf("succeeded before the restart: %q", succeeded)
	}

	h.start(t, effects.connector(0, nil), 2)

	h.reconcile(t, accepted, 30*time.Second)
	effects.onceEach(t, accepted)
}

const killedWorkerURL = "AREA_TEST_KILLED_WORKER_URL"

// TestKilledWorkerProcess is not a test of its own: it is the worker process
// that TestRunsOfAKilledWorker kills. Its message reaction never returns.
func TestKilledWorkerProcess(t *testing.T) {
	url := os.Getenv(killedWorkerURL)
	if url == "" {
		t.Skip("run by TestRunsOfAKilledWorker")
	}
	pool, err := database.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	h := harness{pool: pool}
	effects := &recorder{}
	h.start(t, effects.connector(0, func(r engine.Reaction) bool {
		if r.Capability != "message.post" {
			return false
		}
		_, _ = fmt.Fprintln(os.Stdout, "blocked")
		return true
	}), 2)
	time.Sleep(time.Minute)
}

// A killed worker leaves its jobs running. River gives them to another worker
// once they are older than the run timeout, 10 minutes: the test ages them
// instead of waiting.
func TestRunsOfAKilledWorker(t *testing.T) {
	h := newStoppedHarness(t)
	ctx := context.Background()
	accepted := h.submit(t, batch)

	process := exec.Command(os.Args[0], "-test.run=^TestKilledWorkerProcess$")
	process.Env = append(os.Environ(), killedWorkerURL+"="+h.pool.Config().ConnString())
	output, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Process.Kill() })
	blocked := make(chan struct{}, batch)
	go func() {
		for lines := bufio.NewScanner(output); lines.Scan(); {
			if lines.Text() == "blocked" {
				blocked <- struct{}{}
			}
		}
	}()
	for range 2 {
		select {
		case <-blocked:
		case <-time.After(20 * time.Second):
			t.Fatal("the worker process did not reach its reactions")
		}
	}
	if err := process.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = process.Wait()

	tag, err := h.pool.Exec(ctx, `UPDATE river_job SET attempted_at = now() - interval '11 minutes' WHERE state = 'running'`)
	if err != nil || tag.RowsAffected() != 2 {
		t.Fatalf("age the interrupted jobs: %d, %v", tag.RowsAffected(), err)
	}

	effects := &recorder{}
	h.start(t, effects.connector(0, nil), 2)

	// The leader election, then the rescuer, which runs every 30 seconds.
	h.reconcile(t, accepted, 90*time.Second)
	// The killed process created the two issues of its interrupted runs: the
	// new one must not create them again.
	effects.mu.Lock()
	defer effects.mu.Unlock()
	issues, messages := 0, 0
	for _, id := range accepted {
		issues += effects.effects[id+":issue"]
		messages += effects.effects[id+":notify"]
	}
	if issues != batch-2 || messages != batch {
		t.Errorf("issues = %d, messages = %d, want %d and %d", issues, messages, batch-2, batch)
	}
}

// A slow connector never runs in more runs at once than the worker allows.
func TestSlowConnectorAtTwoConcurrencySettings(t *testing.T) {
	for _, concurrency := range []int{1, 4} {
		t.Run(fmt.Sprint(concurrency), func(t *testing.T) {
			h := newStoppedHarness(t)
			accepted := h.submit(t, batch)
			effects := &recorder{}
			started := time.Now()

			h.start(t, effects.connector(200*time.Millisecond, nil), concurrency)

			h.reconcile(t, accepted, 30*time.Second)
			t.Logf("concurrency %d: %d runs in %s", concurrency, batch, time.Since(started).Round(100*time.Millisecond))
			effects.onceEach(t, accepted)
			if effects.peak != concurrency {
				t.Errorf("calls at once = %d, want %d", effects.peak, concurrency)
			}
		})
	}
}

// A provider that never answers is given 30 seconds, as documented.
func TestCallToASilentProviderEnds(t *testing.T) {
	h := newStoppedHarness(t)
	var took time.Duration
	h.start(t, connectorFunc(func(ctx context.Context, _ engine.Reaction) (map[string]any, error) {
		started := time.Now()
		<-ctx.Done()
		took = time.Since(started)
		return nil, ctx.Err()
	}), 1)
	ctx := context.Background()
	eventID := h.scalar(t, `INSERT INTO hook_events (workflow_id, external_id, payload)
		VALUES ($1, 'silent', '{"subject":"Bug","body":"b"}') RETURNING id`, h.workflowID)
	runID := h.scalar(t, `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2) RETURNING id`, h.workflowID, eventID)
	if _, err := h.client.Insert(ctx, engine.RunArgs{RunID: runID}, &river.InsertOpts{MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}

	limit := time.After(40 * time.Second)
	select {
	case <-h.events:
	case <-limit:
		t.Fatal("the call did not end within 40s")
	}

	if took < 29*time.Second || took > 31*time.Second {
		t.Errorf("the call ended after %s, want 30s", took)
	}
	if run := h.run(t, runID); run.Status != "failed" {
		t.Errorf("status = %s, want failed", run.Status)
	}
}
