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

func (s *Store) checkTrigger(trigger Node) []Problem {
	if s.pollers != nil && !s.pollers[PollerKey(trigger.Service, trigger.Capability)] {
		return []Problem{{Code: CodeTriggerUnavailable, NodeID: trigger.ID, Field: "capability_id"}}
	}
	return nil
}

// SetEnabled checks ownership and subscriptions under the same lock used by
// edits and event ingestion. Repeated requests preserve the polling boundary.
func (s *Store) SetEnabled(ctx context.Context, userID, id string, enabled bool) (Workflow, []Problem, error) {
	w := Workflow{ID: id}
	problems, err := s.inTx(ctx, func(tx pgx.Tx) ([]Problem, error) {
		err := tx.QueryRow(ctx, `SELECT name, enabled FROM workflows
			WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, userID).Scan(&w.Name, &w.Enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if err := readGraph(ctx, tx, &w); err != nil {
			return nil, err
		}
		if enabled {
			if problems := s.checkTrigger(w.Trigger); len(problems) > 0 {
				return problems, nil
			}
			if problems, err := s.check(ctx, tx, userID, w.Definition); err != nil || len(problems) > 0 {
				return problems, err
			}
		}
		if w.Enabled == enabled {
			return nil, nil
		}
		w.Enabled = enabled
		_, err = tx.Exec(ctx, `UPDATE workflows SET enabled=$2, updated_at=clock_timestamp(),
			enabled_since=clock_timestamp() WHERE id=$1`, id, enabled)
		return nil, err
	})
	return w, problems, err
}
