// Package engine owns workflow runs: it queues them and executes them in the
// worker.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/workflows"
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

// maxAttempts bounds how many times a run is tried. River waits longer before
// each new attempt.
const maxAttempts = 4

// InsertOpts applies the retry limit to every run job.
func (RunArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: maxAttempts} }

// Config is what the engine needs to execute workflows.
type Config struct {
	// Services is the catalogue the definitions were validated against.
	Services  []catalog.Service
	Connector Connector
}

// RunWorker works RunArgs jobs.
type RunWorker struct {
	river.WorkerDefaults[RunArgs]
	pool   *pgxpool.Pool
	logger *slog.Logger
	engine Engine
}

// NewRunWorker returns the worker of RunArgs jobs.
func NewRunWorker(pool *pgxpool.Pool, logger *slog.Logger, config Config) *RunWorker {
	return &RunWorker{pool: pool, logger: logger, engine: Engine{
		Services: config.Services, Connector: config.Connector, Store: checkpointStore{pool},
	}}
}

// Work executes the run. A redelivered job resumes after the last checkpoint,
// and does nothing when the run is finished, or deleted with its workflow.
//
// A failure that another attempt could fix is returned to River, which retries
// the job; the run stays running meanwhile. A permanent failure, or the last
// attempt, marks the run failed.
func (w *RunWorker) Work(ctx context.Context, job *river.Job[RunArgs]) error {
	runID := job.Args.RunID

	// 'running' is accepted too: an earlier attempt may have stopped there.
	var workflowID, eventID string
	err := w.pool.QueryRow(ctx, `
		UPDATE runs SET status = 'running', started_at = COALESCE(started_at, now())
		WHERE id = $1 AND status IN ('queued', 'running')
		RETURNING workflow_id, event_id`, runID).Scan(&workflowID, &eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		w.logger.InfoContext(ctx, "run has nothing left to do", "run_id", runID, "job_id", job.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("start run %s: %w", runID, err)
	}
	log := w.logger.With("run_id", runID, "workflow_id", workflowID, "job_id", job.ID, "attempt", job.Attempt)

	failure := w.execute(ctx, runID, workflowID, eventID)
	if errors.Is(failure, workflows.ErrNotFound) {
		log.InfoContext(ctx, "run deleted with its workflow")
		return nil
	}
	if failure == nil {
		if err := w.finish(ctx, runID, "succeeded", nil); err != nil {
			return err
		}
		log.InfoContext(ctx, "run succeeded")
		return nil
	}

	var node *NodeError
	permanent := errors.As(failure, &node) && node.Permanent
	if !permanent && job.Attempt < job.MaxAttempts {
		log.WarnContext(ctx, "run attempt failed", "error", failure)
		return fmt.Errorf("run %s: %w", runID, failure)
	}
	// The error of a node is written for the user. Others can name internals.
	reason := "internal error"
	if node != nil {
		reason = failure.Error()
	}
	if err := w.finish(ctx, runID, "failed", &reason); err != nil {
		return err
	}
	log.WarnContext(ctx, "run failed", "error", failure)
	if permanent {
		return river.JobCancel(fmt.Errorf("run %s: %w", runID, failure))
	}
	return fmt.Errorf("run %s: %w", runID, failure)
}

func (w *RunWorker) execute(ctx context.Context, runID, workflowID, eventID string) error {
	userID, workflow, err := workflows.Load(ctx, w.pool, workflowID)
	if err != nil {
		return fmt.Errorf("load workflow: %w", err)
	}
	var payload []byte
	if err := w.pool.QueryRow(ctx, `SELECT payload FROM hook_events WHERE id = $1`, eventID).Scan(&payload); err != nil {
		return fmt.Errorf("load event: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var event map[string]any
	if err := decoder.Decode(&event); err != nil {
		return fmt.Errorf("decode event: %w", err)
	}
	return w.engine.Execute(ctx, Execution{
		RunID: runID, UserID: userID, Event: event, Definition: workflow.Definition,
	})
}

// finish outlives a cancelled job, so that a run whose nodes are done does not
// stay running.
func (w *RunWorker) finish(ctx context.Context, runID, status string, reason *string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
	defer cancel()
	if _, err := w.pool.Exec(ctx, `
		UPDATE runs SET status = $2, error = $3, finished_at = now()
		WHERE id = $1 AND status = 'running'`, runID, status, reason); err != nil {
		return fmt.Errorf("finish run %s: %w", runID, err)
	}
	return nil
}
