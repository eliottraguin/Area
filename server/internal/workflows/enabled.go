// Package workflows is the port of the module that owns workflow definitions.
package workflows

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// LockEnabled reports whether the workflow exists and is enabled, and keeps it
// that way until tx ends: disabling or deleting it waits for the commit.
func LockEnabled(ctx context.Context, tx pgx.Tx, workflowID string) (bool, error) {
	var enabled bool
	err := tx.QueryRow(ctx, `SELECT enabled FROM workflows WHERE id = $1 FOR SHARE`, workflowID).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock workflow: %w", err)
	}
	return enabled, nil
}
