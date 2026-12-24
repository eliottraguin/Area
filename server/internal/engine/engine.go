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
	"runtime/debug"
	"time"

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
// once tx commits, or neither does. The run keeps the definition the workflow
// has now.
func Enqueue(ctx context.Context, tx pgx.Tx, jobs *river.Client[pgx.Tx], workflowID, eventID string) (string, error) {
	definition, err := snapshot(ctx, tx, workflowID)
	if err != nil {
		return "", err
	}
	var runID string
	err = tx.QueryRow(ctx,
		`INSERT INTO runs (workflow_id, event_id, definition) VALUES ($1, $2, $3) RETURNING id`,
		workflowID, eventID, definition).Scan(&runID)
	if err != nil {
		return "", fmt.Errorf("insert run: %w", err)
	}
	if _, err := jobs.InsertTx(ctx, tx, RunArgs{RunID: runID}, nil); err != nil {
		return "", fmt.Errorf("insert run job: %w", err)
	}
	return runID, nil
}

// snapshot encodes the definition of a workflow, as a run stores it.
func snapshot(ctx context.Context, tx pgx.Tx, workflowID string) ([]byte, error) {
	definition, err := workflows.Snapshot(ctx, tx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("read the definition: %w", err)
	}
	encoded, err := json.Marshal(definition)
	if err != nil {
		return nil, fmt.Errorf("encode the definition: %w", err)
	}
	return encoded, nil
}

// decode reads stored JSON. Numbers stay as written: a float64 would round
// large identifiers.
func decode(data []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(into)
}

// maxAttempts bounds how many times a run is tried. River waits longer before
// each new attempt.
const maxAttempts = 4

// InsertOpts applies the retry limit to every run job.
func (RunArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: maxAttempts} }

// runTimeout bounds one attempt of a run. Each reaction has its own shorter
// limit: this one only has to fit all of them.
const runTimeout = 10 * time.Minute

// Config is what the engine needs to execute workflows.
type Config struct {
	// Services is the catalogue the definitions were validated against.
	Services  []catalog.Service
	Connector Connector
	Triggers  map[string]func(context.Context, string) error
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
		Services: config.Services, Connector: config.Connector, Triggers: config.Triggers, Store: checkpointStore{pool}, Logger: logger,
	}}
}

// Timeout replaces the timeout of the River client, too short for a run that
// makes several calls to providers.
func (w *RunWorker) Timeout(*river.Job[RunArgs]) time.Duration { return runTimeout }

// Work executes the run. A redelivered job resumes after the last checkpoint,
// and does nothing when the run is finished, or deleted with its workflow.
//
// A failure that another attempt could fix is returned to River, which retries
// the job; the run stays running meanwhile. A permanent failure, or the last
// attempt, marks the run failed.
func (w *RunWorker) Work(ctx context.Context, job *river.Job[RunArgs]) error {
	runID := job.Args.RunID

	// 'running' is accepted too: an earlier attempt may have stopped there.
	var workflowID, eventID, userID string
	var definition []byte
	err := w.pool.QueryRow(ctx, `
		UPDATE runs r SET status = 'running', started_at = COALESCE(r.started_at, now())
		FROM workflows w
		WHERE r.id = $1 AND r.status IN ('queued', 'running') AND w.id = r.workflow_id
		RETURNING r.workflow_id, r.event_id, w.user_id, r.definition`,
		runID).Scan(&workflowID, &eventID, &userID, &definition)
	if errors.Is(err, pgx.ErrNoRows) {
		w.logger.InfoContext(ctx, "run has nothing left to do", "run_id", runID, "job_id", job.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("start run %s: %w", runID, err)
	}
	log := w.logger.With("run_id", runID, "workflow_id", workflowID, "job_id", job.ID, "attempt", job.Attempt)

	failure := w.execute(ctx, Execution{RunID: runID, UserID: userID}, workflowID, eventID, definition)
	if failure == nil {
		if err := w.finish(ctx, runID, "succeeded", nil); err != nil {
			return err
		}
		log.InfoContext(ctx, "run succeeded")
		return nil
	}

	var node *NodeError
	permanent := errors.As(failure, &node) && node.Permanent
	if node != nil && node.RetryAfter > 0 && !permanent {
		log.WarnContext(ctx, "run deferred by provider", "retry_after", node.RetryAfter)
		return river.JobSnooze(node.RetryAfter)
	}
	// A job queued by an earlier release carries a higher limit than ours.
	if !permanent && job.Attempt < min(job.MaxAttempts, maxAttempts) {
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

// execute loads what is left of x and runs it. A panic becomes an error, so
// that the last attempt marks the run failed instead of leaving it running.
func (w *RunWorker) execute(ctx context.Context, x Execution, workflowID, eventID string, definition []byte) (err error) {
	defer func() {
		// The value of a panic can hold a secret: only its type is logged.
		if p := recover(); p != nil {
			w.logger.ErrorContext(ctx, "run panicked",
				"run_id", x.RunID, "panic_type", fmt.Sprintf("%T", p), "stack", string(debug.Stack()))
			err = errors.New("run panicked")
		}
	}()

	// A run created by an earlier release has no definition: it takes the
	// current one, and keeps it for its next attempts.
	if definition == nil {
		err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
			var err error
			if definition, err = snapshot(ctx, tx, workflowID); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE runs SET definition = $2 WHERE id = $1`, x.RunID, definition)
			return err
		})
		if err != nil {
			return fmt.Errorf("keep the definition: %w", err)
		}
	}
	if err := decode(definition, &x.Definition); err != nil {
		return fmt.Errorf("decode the definition: %w", err)
	}
	var payload []byte
	if err := w.pool.QueryRow(ctx, `SELECT payload FROM hook_events WHERE id = $1`, eventID).Scan(&payload); err != nil {
		return fmt.Errorf("load event: %w", err)
	}
	if err := decode(payload, &x.Event); err != nil {
		return fmt.Errorf("decode event: %w", err)
	}
	return w.engine.Execute(ctx, x)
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

// FailTrigger writes terminal history without scheduling any reactions.
func FailTrigger(ctx context.Context, tx pgx.Tx, workflowID, eventID, key string, f *NodeError) error {
	definition, err := snapshot(ctx, tx, workflowID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH failed AS (
			INSERT INTO runs(workflow_id,event_id,definition,status,started_at,finished_at,error)
			VALUES($1,$2,$3,'failed',now(),now(),$4) RETURNING id)
			INSERT INTO run_checkpoints(run_id,node_key,status,error_code,error,started_at)
			SELECT id,$5,'failed',$6,$4,now() FROM failed`, workflowID, eventID, definition, f.Message, key, f.Code)
	return err
}
