package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// HeartbeatInterval is how often a running worker records that it is alive.
const HeartbeatInterval = health.WorkerHeartbeatInterval

// HeartbeatMaxAge is the age past which /health reports the worker as stale:
// three missed beats, so one slow write does not raise an alarm.
const HeartbeatMaxAge = health.WorkerHeartbeatMaxAge

// Heartbeat records a beat at once, then every interval, until ctx is done.
// A failed write is logged and retried at the next tick: the health check
// reports the worker as stale if writes keep failing.
func Heartbeat(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		writeCtx, cancel := context.WithTimeout(ctx, interval)
		_, err := pool.Exec(writeCtx, `
			INSERT INTO worker_heartbeat (beat_at) VALUES (now())
			ON CONFLICT (id) DO UPDATE SET beat_at = excluded.beat_at`)
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.Warn("worker heartbeat not recorded", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// PollHeartbeat advertises only queues this worker can actually consume.
func PollHeartbeat(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, interval time.Duration, pollers hooks.Pollers) {
	id := uuid.New()
	queues := make([]string, 0, len(pollers))
	for source := range pollers {
		queues = append(queues, source.Queue())
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		writeCtx, cancel := context.WithTimeout(ctx, interval)
		_, err := pool.Exec(writeCtx, `INSERT INTO poll_worker_capabilities (worker_id,queues,beat_at)
			VALUES ($1,$2,clock_timestamp()) ON CONFLICT (worker_id)
			DO UPDATE SET queues=excluded.queues,beat_at=excluded.beat_at`, id, queues)
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.Warn("poll worker capabilities not recorded")
		}
		select {
		case <-ctx.Done():
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), interval)
			_, _ = pool.Exec(cleanupCtx, `DELETE FROM poll_worker_capabilities WHERE worker_id=$1`, id)
			cleanupCancel()
			return
		case <-ticker.C:
		}
	}
}

// HeartbeatCheck returns a health check that fails with health.ErrStale when
// no worker has beaten within maxAge. Ages are computed by PostgreSQL alone.
func HeartbeatCheck(pool *pgxpool.Pool, maxAge time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		var fresh bool
		err := pool.QueryRow(ctx,
			`SELECT beat_at > now() - make_interval(secs => $1) FROM worker_heartbeat`,
			maxAge.Seconds()).Scan(&fresh)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("no worker has ever beaten: %w", health.ErrStale)
		}
		if err != nil {
			return err
		}
		if !fresh {
			return health.ErrStale
		}
		return nil
	}
}
