package github

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/engine"
)

type issueAttempts struct{ pool *pgxpool.Pool }

// reserve prevents repeating an external write whose outcome is unknown.
func (a issueAttempts) reserve(ctx context.Context, run, node string) error {
	var expired bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM github_rate_limit_windows
		WHERE run_id=$1 AND node_key=$2 AND started_at + interval '1 hour' <= clock_timestamp())`, run, node).Scan(&expired)
	if err != nil {
		return err
	}
	if expired {
		return &engine.NodeError{Code: "rate_limit_timeout", Message: "GitHub rate limit exceeds the one-hour retry window", Permanent: true}
	}
	tag, err := a.pool.Exec(ctx, `INSERT INTO github_issue_attempts(run_id,node_key)
		VALUES ($1,$2) ON CONFLICT DO NOTHING`, run, node)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return uncertainIssue()
	}
	return nil
}

func (a issueAttempts) release(ctx context.Context, run, node string) error {
	_, err := a.pool.Exec(ctx, `DELETE FROM github_issue_attempts WHERE run_id=$1 AND node_key=$2`, run, node)
	return err
}

// rateLimited records the first explicit refusal and releases the reservation
// atomically. The one-hour budget survives worker restarts and snoozes.
func (a issueAttempts) rateLimited(ctx context.Context, run, node string, header http.Header) error {
	delay := time.Minute
	if value := header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
			// A value over one hour cannot fit the retry budget. Cap it
			// before converting to time.Duration to avoid integer overflow.
			if seconds > 3600 {
				delay = time.Hour + time.Second
			} else {
				delay = time.Duration(seconds) * time.Second
			}
		} else if date, err := http.ParseTime(value); err == nil {
			delay = time.Until(date)
		} else {
			return &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	} else if value := header.Get("X-RateLimit-Reset"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
			delay = time.Until(time.Unix(seconds, 0))
		} else {
			return &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	}
	if delay < time.Second {
		delay = time.Second
	}
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var started, now time.Time
	err = tx.QueryRow(ctx, `INSERT INTO github_rate_limit_windows (run_id,node_key)
		VALUES ($1,$2) ON CONFLICT (run_id,node_key) DO UPDATE SET node_key=EXCLUDED.node_key
		RETURNING started_at,clock_timestamp()`, run, node).Scan(&started, &now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM github_issue_attempts WHERE run_id=$1 AND node_key=$2`, run, node); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if now.Add(delay).After(started.Add(time.Hour)) {
		return &engine.NodeError{Code: "rate_limit_timeout", Message: "GitHub rate limit exceeds the one-hour retry window", Permanent: true}
	}
	return &engine.NodeError{Code: "rate_limited", Message: "GitHub rate limit reached", RetryAfter: delay}
}
