// Package worker runs the River job queue: the background process that
// executes workflow runs without any client being open.
//
// It registers the jobs of the business modules, including the delivery of
// local account confirmation mail, plus a no-op job that lets an operator check
// that jobs flow.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

// DefaultMaxWorkers is the number of runs one process executes at a time when
// none is configured.
const DefaultMaxWorkers = 10

// jobTimeout bounds one attempt of a job. The run worker replaces it with its
// own longer limit.
const jobTimeout = time.Minute

// rescueAfter is how long a job stays running before River considers its
// worker dead. River never rescues a job younger than its own timeout.
const rescueAfter = 5 * time.Minute

// stopTimeout is how long running jobs get to finish on shutdown before
// their contexts are cancelled.
const stopTimeout = 10 * time.Second

// NoopArgs is a job that does nothing. It lets an operator check that jobs
// flow end to end without creating a run.
type NoopArgs struct{}

// Kind identifies the job in the river_job table.
func (NoopArgs) Kind() string { return "noop" }

type noopWorker struct {
	river.WorkerDefaults[NoopArgs]
	logger *slog.Logger
}

func (w *noopWorker) Work(_ context.Context, job *river.Job[NoopArgs]) error {
	w.logger.Info("noop job done", "job_id", job.ID)
	return nil
}

// NewClient returns a River client that works the default queue with the
// registered jobs, over the runtime role's pool. maxWorkers is the number of
// jobs of that queue executed at a time, and must be positive.
func NewClient(pool *pgxpool.Pool, logger *slog.Logger, key [32]byte, send func(context.Context, string, string, time.Time) error, runs engine.Config, pollers hooks.Pollers, maxWorkers int) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &noopWorker{logger: logger})
	river.AddWorker(workers, engine.NewRunWorker(pool, logger, runs))
	river.AddWorker(workers, &confirmationWorker{pool: pool, key: key, send: send})
	config := &river.Config{
		JobTimeout:           jobTimeout,
		RescueStuckJobsAfter: rescueAfter,
		Logger:               logger,
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
			confirmationQueue:  {MaxWorkers: 2},
		},
		Workers: workers,
	}
	events, err := hooks.NewService(pool, logger)
	if err != nil {
		return nil, err
	}
	registerPolling(config, events, pollers)
	client, err := river.NewClient(riverpgxv5.New(pool), config)
	if err != nil {
		return nil, fmt.Errorf("river client: %w", err)
	}
	return client, nil
}

// Run starts the client and works jobs until ctx is done, then stops
// gracefully: running jobs get stopTimeout to finish, then are cancelled.
func Run(ctx context.Context, client *river.Client[pgx.Tx]) error {
	// Cancelling Start's context would cancel running jobs at once; shutdown
	// goes through Stop below instead.
	if err := client.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start river: %w", err)
	}
	<-ctx.Done()

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	err := client.Stop(stopCtx)
	if errors.Is(err, context.DeadlineExceeded) {
		cancelCtx, cancelCancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
		defer cancelCancel()
		err = client.StopAndCancel(cancelCtx)
	}
	if err != nil {
		return fmt.Errorf("stop river: %w", err)
	}
	return nil
}
