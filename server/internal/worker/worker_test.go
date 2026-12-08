package worker_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// The runtime role alone, without the migration bookkeeping tables, must be
// enough for River to start, work a job and stop.
func TestWorkerRunsAJobAsTheRuntimeRole(t *testing.T) {
	ctx := context.Background()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	client, err := worker.NewClient(pool, quiet)
	if err != nil {
		t.Fatal(err)
	}
	completed, cancelSub := client.Subscribe(river.EventKindJobCompleted)
	defer cancelSub()

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.Run(runCtx, client) }()

	if _, err := client.Insert(ctx, worker.NoopArgs{}, nil); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	select {
	case ev := <-completed:
		if ev.Job.Kind != "noop" {
			t.Fatalf("completed job kind = %q, want noop", ev.Job.Kind)
		}
	case err := <-done:
		t.Fatalf("worker stopped early: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("the job was not worked within 15s")
	}

	stop()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
}
