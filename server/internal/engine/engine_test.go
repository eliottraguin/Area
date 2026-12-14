package engine_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

// A job can be delivered again, after a crash or a rescue: it must finish an
// interrupted run and leave the others alone.
func TestRedeliveredJobs(t *testing.T) {
	ctx := context.Background()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	scalar := func(query string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, query, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return v
	}
	userID := scalar(`INSERT INTO users (email) VALUES ('ada@example.test') RETURNING id`)
	workflowID := scalar(`INSERT INTO workflows (user_id, name) VALUES ($1, 'w') RETURNING id`, userID)
	if _, err := pool.Exec(ctx, `INSERT INTO nodes (workflow_id, key, kind, service, type)
		VALUES ($1, 'opened', 'trigger', 'github', 'issue.opened')`, workflowID); err != nil {
		t.Fatal(err)
	}
	run := func(externalID, status string) string {
		t.Helper()
		eventID := scalar(`INSERT INTO hook_events (workflow_id, external_id, payload)
			VALUES ($1, $2, '{}') RETURNING id`, workflowID, externalID)
		return scalar(`INSERT INTO runs (workflow_id, event_id, status, started_at, finished_at)
			VALUES ($1, $2, $3, '2000-01-01Z', CASE WHEN $3 <> 'running' THEN '2000-01-02Z'::timestamptz END)
			RETURNING id`, workflowID, eventID, status)
	}
	interrupted := run("interrupted", "running")
	succeeded := run("succeeded", "succeeded")
	cancelled := run("cancelled", "cancelled")
	const deleted = "019a0000-0000-7000-8000-000000000000"
	state := func(runID string) string {
		t.Helper()
		return scalar(`SELECT concat_ws(' ', status, started_at = '2000-01-01Z', finished_at = '2000-01-02Z')
			FROM runs WHERE id = $1`, runID)
	}

	client, err := worker.NewClient(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), [32]byte{1}, func(context.Context, string, string, time.Time) error { return nil }, engine.Config{}, nil, worker.DefaultMaxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	completed, unsubscribe := client.Subscribe(river.EventKindJobCompleted)
	defer unsubscribe()
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.Run(runCtx, client) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("worker: %v", err)
		}
	}()

	jobs := []string{interrupted, succeeded, cancelled, deleted}
	waiting := make(map[int64]bool)
	for _, runID := range jobs {
		job, err := client.Insert(ctx, engine.RunArgs{RunID: runID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		waiting[job.Job.ID] = true
	}
	timeout := time.After(15 * time.Second)
	for len(waiting) > 0 {
		select {
		case event := <-completed:
			delete(waiting, event.Job.ID)
		case <-timeout:
			t.Fatal("the jobs were not completed within 15s")
		}
	}

	// status, start time kept, end time kept
	for runID, want := range map[string]string{
		interrupted: "succeeded t f",
		succeeded:   "succeeded t t",
		cancelled:   "cancelled t t",
	} {
		if got := state(runID); got != want {
			t.Errorf("run = %q, want %q", got, want)
		}
	}
}
