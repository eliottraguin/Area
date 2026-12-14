// Package effects records external writes whose outcome may be uncertain.
package effects

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrAlreadyAttempted = errors.New("external effect already attempted")
	ErrWindowExpired    = errors.New("external effect retry window expired")
)

// Store uses the connector's existing tables, preserving pending attempts
// across deployments. Table names are identifiers, never SQL fragments.
type Store struct {
	pool     *pgxpool.Pool
	attempts string
	windows  string
}

func New(pool *pgxpool.Pool, attempts, windows string) Store {
	return Store{pool: pool, attempts: pgx.Identifier{attempts}.Sanitize(), windows: pgx.Identifier{windows}.Sanitize()}
}

func (s Store) Reserve(ctx context.Context, run, node string) error {
	var expired bool
	query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE run_id=$1 AND node_key=$2 AND started_at + interval '1 hour' <= clock_timestamp())`, s.windows)
	if err := s.pool.QueryRow(ctx, query, run, node).Scan(&expired); err != nil {
		return err
	}
	if expired {
		return ErrWindowExpired
	}
	query = fmt.Sprintf(`INSERT INTO %s(run_id,node_key) VALUES ($1,$2) ON CONFLICT DO NOTHING`, s.attempts)
	tag, err := s.pool.Exec(ctx, query, run, node)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAlreadyAttempted
	}
	return nil
}

func (s Store) Release(ctx context.Context, run, node string) error {
	_, err := s.pool.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE run_id=$1 AND node_key=$2`, s.attempts), run, node)
	return err
}

// RateLimited records the first explicit refusal and releases the reservation
// in the same transaction. The budget survives restarts and queued retries.
func (s Store) RateLimited(ctx context.Context, run, node string, delay time.Duration) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var started, now time.Time
	query := fmt.Sprintf(`INSERT INTO %s (run_id,node_key) VALUES ($1,$2)
		ON CONFLICT (run_id,node_key) DO UPDATE SET node_key=EXCLUDED.node_key RETURNING started_at,clock_timestamp()`, s.windows)
	if err := tx.QueryRow(ctx, query, run, node).Scan(&started, &now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE run_id=$1 AND node_key=$2`, s.attempts), run, node); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if delay > time.Hour || now.Add(delay).After(started.Add(time.Hour)) {
		return ErrWindowExpired
	}
	return nil
}
