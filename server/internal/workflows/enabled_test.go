package workflows_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// Needs AREA_TEST_DATABASE_URL (see package dbtest).

func TestLockEnabledHoldsOffDisablingUntilCommit(t *testing.T) {
	ctx := context.Background()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var workflowID string
	if err := pool.QueryRow(ctx, `
		WITH u AS (INSERT INTO users (email) VALUES ('ada@example.test') RETURNING id)
		INSERT INTO workflows (user_id, name, enabled) SELECT id, 'w', true FROM u
		RETURNING id`).Scan(&workflowID); err != nil {
		t.Fatal(err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if enabled, err := workflows.LockEnabled(ctx, tx, workflowID); err != nil || !enabled {
		t.Fatalf("LockEnabled = %t, %v", enabled, err)
	}

	// Another session gives up waiting for the row: lock_not_available.
	other, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(ctx) }()
	if _, err := other.Exec(ctx, `SET LOCAL lock_timeout = '200ms'`); err != nil {
		t.Fatal(err)
	}
	const disable = `UPDATE workflows SET enabled = false WHERE id = $1`
	_, err = other.Exec(ctx, disable, workflowID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("disabling during the transaction: %v, want lock_not_available", err)
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, disable, workflowID); err != nil {
		t.Fatalf("disabling after the commit: %v", err)
	}
}
