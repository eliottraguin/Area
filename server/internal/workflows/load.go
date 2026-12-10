package workflows

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Load returns a saved workflow and the user who owns it. It is meant for the
// worker, which runs without a session: a request must use Store.Get, which
// checks the owner. It returns ErrNotFound for a deleted workflow.
func Load(ctx context.Context, pool *pgxpool.Pool, id string) (userID string, w Workflow, err error) {
	err = pool.QueryRow(ctx, `SELECT user_id FROM workflows WHERE id = $1`, id).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", Workflow{}, ErrNotFound
	}
	if err != nil {
		return "", Workflow{}, fmt.Errorf("read the owner of the workflow: %w", err)
	}
	w, err = NewStore(pool, nil).Get(ctx, userID, id)
	return userID, w, err
}
