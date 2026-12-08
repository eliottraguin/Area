// Package engine owns workflow runs: it queues them and executes them in the
// worker.
package engine

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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
