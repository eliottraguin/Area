package workflows

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Snapshot returns the definition of a workflow as it is now, for a run to
// keep. It does not check the owner: a request must use Store.Get. The workflow
// cannot be edited until tx ends. It returns ErrNotFound for a deleted one.
func Snapshot(ctx context.Context, tx pgx.Tx, id string) (Definition, error) {
	w := Workflow{ID: id}
	err := tx.QueryRow(ctx, `SELECT name FROM workflows WHERE id = $1 FOR SHARE`, id).Scan(&w.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return Definition{}, ErrNotFound
	}
	if err != nil {
		return Definition{}, fmt.Errorf("lock workflow: %w", err)
	}
	if err := readGraph(ctx, tx, &w); err != nil {
		return Definition{}, err
	}
	return w.Definition, nil
}
