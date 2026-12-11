package worker_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/health"
	"github.com/eliottraguin/area/server/internal/worker"
)

func TestHeartbeatCheckFollowsTheWorker(t *testing.T) {
	ctx := context.Background()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	check := worker.HeartbeatCheck(pool, worker.HeartbeatMaxAge)

	if err := check(ctx); !errors.Is(err, health.ErrStale) {
		t.Fatalf("before any beat: err = %v, want stale", err)
	}

	beatCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		worker.Heartbeat(beatCtx, pool, quiet, time.Hour)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for check(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("no fresh heartbeat after the first beat")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done

	// A worker that stopped beating long enough ago is stale.
	if _, err := pool.Exec(ctx, `UPDATE worker_heartbeat SET beat_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if err := check(ctx); !errors.Is(err, health.ErrStale) {
		t.Fatalf("after a minute without beats: err = %v, want stale", err)
	}
}
