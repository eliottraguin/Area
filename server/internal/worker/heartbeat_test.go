package worker_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/hooks"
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

func TestPollHeartbeatAdvertisesAndRemovesCapabilities(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	source := hooks.Source{Service: "gmail", Capability: "message.received"}
	pollers := hooks.Pollers{source: func(context.Context, hooks.PollRequest) (hooks.Page, error) {
		return hooks.Page{}, nil
	}}
	beatCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		worker.PollHeartbeat(beatCtx, pool, quiet, time.Second, pollers)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM poll_worker_capabilities WHERE $1=ANY(queues)`, source.Queue()).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("capability not advertised")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM poll_worker_capabilities`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("capability not removed: count=%d, err=%v", count, err)
	}
}
