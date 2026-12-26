package github

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors/internal/effects"
	"github.com/eliottraguin/area/server/internal/engine"
)

type issueAttempts struct {
	pool      *pgxpool.Pool
	uncertain func() error
}

func (a issueAttempts) store() effects.Store {
	return effects.New(a.pool, "github_issue_attempts", "github_rate_limit_windows")
}

func (a issueAttempts) reserve(ctx context.Context, run, node string) error {
	err := a.store().Reserve(ctx, run, node)
	switch {
	case errors.Is(err, effects.ErrAlreadyAttempted):
		return a.uncertain()
	case errors.Is(err, effects.ErrWindowExpired):
		return rateLimitTimeout()
	default:
		return err
	}
}

func rateLimitTimeout() *engine.NodeError {
	return &engine.NodeError{Code: "rate_limit_timeout", Message: "GitHub rate limit exceeds the one-hour retry window", Permanent: true}
}

func (a issueAttempts) release(ctx context.Context, run, node string) error {
	return a.store().Release(ctx, run, node)
}

// rateLimited records the first explicit refusal and releases the reservation
// atomically. The one-hour budget survives worker restarts and snoozes.
func (a issueAttempts) rateLimited(ctx context.Context, run, node string, limit *engine.NodeError) error {
	err := a.store().RateLimited(ctx, run, node, limit.RetryAfter)
	if errors.Is(err, effects.ErrWindowExpired) {
		return rateLimitTimeout()
	}
	if err != nil {
		return err
	}
	return limit
}
