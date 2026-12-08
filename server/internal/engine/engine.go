// Package engine owns workflow runs: it queues them and executes them in the
// worker.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// RunArgs is the River job of one run. It carries the identifier only: the
// worker reads the rest from the database, and no user data sits in the queue.
type RunArgs struct {
	RunID string `json:"run_id"`
}

// Kind identifies the job in the river_job table.
func (RunArgs) Kind() string { return "workflow_run" }

// Enqueue creates the queued run of an event and its job in tx, so both exist
// once tx commits, or neither does.
func Enqueue(ctx context.Context, tx pgx.Tx, jobs *river.Client[pgx.Tx], workflowID, eventID string) (string, error) {
	var runID string
	err := tx.QueryRow(ctx,
		`INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2) RETURNING id`,
		workflowID, eventID).Scan(&runID)
	if err != nil {
		return "", fmt.Errorf("insert run: %w", err)
	}
	if _, err := jobs.InsertTx(ctx, tx, RunArgs{RunID: runID}, nil); err != nil {
		return "", fmt.Errorf("insert run job: %w", err)
	}
	return runID, nil
}

// RunWorker works RunArgs jobs. It records the life cycle of the run; no node
// is executed yet, so a run succeeds without any checkpoint.
type RunWorker struct {
	river.WorkerDefaults[RunArgs]
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewRunWorker returns the worker of RunArgs jobs.
func NewRunWorker(pool *pgxpool.Pool, logger *slog.Logger) *RunWorker {
	return &RunWorker{pool: pool, logger: logger}
}

// Work takes the run from queued to succeeded. A redelivered job finds the run
// finished, or deleted with its workflow, and does nothing.
func (w *RunWorker) Work(ctx context.Context, job *river.Job[RunArgs]) error {
	runID := job.Args.RunID

	// 'running' is accepted too: an earlier attempt may have stopped there.
	var workflowID string
	err := w.pool.QueryRow(ctx, `
		UPDATE runs SET status = 'running', started_at = COALESCE(started_at, now())
		WHERE id = $1 AND status IN ('queued', 'running')
		RETURNING workflow_id`, runID).Scan(&workflowID)
	if errors.Is(err, pgx.ErrNoRows) {
		w.logger.InfoContext(ctx, "run has nothing left to do", "run_id", runID, "job_id", job.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("start run %s: %w", runID, err)
	}

	if _, err := w.pool.Exec(ctx, `
		UPDATE runs SET status = 'succeeded', finished_at = now()
		WHERE id = $1 AND status = 'running'`, runID); err != nil {
		return fmt.Errorf("finish run %s: %w", runID, err)
	}
	w.logger.InfoContext(ctx, "run succeeded",
		"run_id", runID, "workflow_id", workflowID, "job_id", job.ID)
	return nil
}
