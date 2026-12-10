package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// checkpointStore is the Store over the run_checkpoints table.
type checkpointStore struct{ pool *pgxpool.Pool }

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s checkpointStore) Checkpoints(ctx context.Context, runID string) (map[string]Checkpoint, error) {
	checkpoints, err := readCheckpoints(ctx, s.pool, runID)
	if err != nil {
		return nil, err
	}
	byNode := make(map[string]Checkpoint, len(checkpoints))
	for _, cp := range checkpoints {
		byNode[cp.NodeID] = cp
	}
	return byNode, nil
}

// readCheckpoints returns those of a run, in the order of execution.
func readCheckpoints(ctx context.Context, q querier, runID string) ([]Checkpoint, error) {
	rows, err := q.Query(ctx, `
		SELECT node_key, position, status, COALESCE(branch, ''), output,
		       COALESCE(error_code, ''), COALESCE(error, ''), attempts, started_at, completed_at
		FROM run_checkpoints WHERE run_id = $1 ORDER BY position, node_key`, runID)
	if err != nil {
		return nil, fmt.Errorf("query checkpoints: %w", err)
	}
	defer rows.Close()
	var out []Checkpoint
	for rows.Next() {
		var cp Checkpoint
		var output []byte
		var code, message string
		var startedAt *time.Time
		if err := rows.Scan(&cp.NodeID, &cp.Position, &cp.Status, &cp.Branch, &output,
			&code, &message, &cp.Attempts, &startedAt, &cp.CompletedAt); err != nil {
			return nil, fmt.Errorf("scan checkpoint: %w", err)
		}
		// Numbers stay as written: a float64 would round large identifiers.
		decoder := json.NewDecoder(bytes.NewReader(output))
		decoder.UseNumber()
		if err := decoder.Decode(&cp.Output); err != nil {
			return nil, fmt.Errorf("decode output of %s: %w", cp.NodeID, err)
		}
		if code != "" {
			cp.Error = &NodeError{Code: code, Message: message}
		}
		if startedAt != nil {
			cp.StartedAt = *startedAt
		}
		out = append(out, cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read checkpoints: %w", err)
	}
	return out, nil
}

func (s checkpointStore) Save(ctx context.Context, runID string, checkpoints ...Checkpoint) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, cp := range checkpoints {
			output := cp.Output
			if output == nil {
				output = map[string]any{}
			}
			encoded, err := json.Marshal(output)
			if err != nil {
				return fmt.Errorf("encode output of %s: %w", cp.NodeID, err)
			}
			var code, message, branch *string
			if cp.Error != nil {
				code, message = &cp.Error.Code, &cp.Error.Message
			}
			if cp.Branch != "" {
				branch = &cp.Branch
			}
			var startedAt *time.Time
			if !cp.StartedAt.IsZero() {
				startedAt = &cp.StartedAt
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO run_checkpoints
					(run_id, node_key, position, status, branch, output, error_code, error, attempts, started_at, completed_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
				ON CONFLICT (run_id, node_key) DO UPDATE SET
					position = EXCLUDED.position, status = EXCLUDED.status, branch = EXCLUDED.branch,
					output = EXCLUDED.output, error_code = EXCLUDED.error_code, error = EXCLUDED.error,
					attempts = EXCLUDED.attempts, started_at = EXCLUDED.started_at, completed_at = EXCLUDED.completed_at
				WHERE run_checkpoints.status <> 'succeeded'`,
				runID, cp.NodeID, cp.Position, cp.Status, branch, encoded, code, message,
				cp.Attempts, startedAt, cp.CompletedAt); err != nil {
				return fmt.Errorf("write checkpoint of %s: %w", cp.NodeID, err)
			}
		}
		return nil
	})
}
