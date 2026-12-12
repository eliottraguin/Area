package worker_test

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

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// runtimeURL provisions a migrated database and returns the runtime role's URL.
func runtimeURL(t *testing.T) string {
	t.Helper()
	_, url := dbtest.New(t)
	return url
}

// The runtime role alone, without the migration bookkeeping tables, must be
// enough for River to start, work a job and stop.
func TestWorkerRunsAJobAsTheRuntimeRole(t *testing.T) {
	ctx := context.Background()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	client, err := worker.NewClient(pool, quiet, [32]byte{1}, func(context.Context, string, string, time.Time) error { return nil }, engine.Config{}, nil)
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
