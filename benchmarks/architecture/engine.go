package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema of the async scenario (database `area`).
const asyncSchema = `
CREATE TABLE IF NOT EXISTS runs (
    id          BIGSERIAL PRIMARY KEY,
    status      TEXT        NOT NULL DEFAULT 'queued',   -- queued | done
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);
-- One row each time a reaction node performs its side effect, retries included.
-- This is what a REAction without protection would do to the third party (e.g. send a mail twice).
CREATE TABLE IF NOT EXISTS executions (
    run_id BIGINT      NOT NULL,
    node   INT         NOT NULL,
    at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- The same side effect guarded by an idempotency key: at most one row per (run, node).
CREATE TABLE IF NOT EXISTS effects (
    idempotency_key TEXT   PRIMARY KEY,
    run_id          BIGINT NOT NULL,
    node            INT    NOT NULL
);`

// Engine simulates the workflow engine: a run walks `nodes` reaction nodes in order, and each node
// waits `delay` to stand for a call to a third party.
type Engine struct {
	pool  *pgxpool.Pool
	nodes int
	delay time.Duration
}

// Execute runs every node of a run. A run executed twice (redelivery after a crash) performs its
// nodes twice, but each effect is stored once thanks to the idempotency key `run:node`.
func (e *Engine) Execute(ctx context.Context, runID int64) error {
	for n := 1; n <= e.nodes; n++ {
		select {
		case <-time.After(e.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, err := e.pool.Exec(ctx,
			`INSERT INTO executions (run_id, node) VALUES ($1, $2)`, runID, n); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx,
			`INSERT INTO effects (idempotency_key, run_id, node) VALUES ($1, $2, $3)
			 ON CONFLICT (idempotency_key) DO NOTHING`,
			fmt.Sprintf("%d:%d", runID, n), runID, n); err != nil {
			return err
		}
	}
	_, err := e.pool.Exec(ctx,
		`UPDATE runs SET status = 'done', finished_at = now() WHERE id = $1`, runID)
	return err
}
