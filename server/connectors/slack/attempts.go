package slack

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/connectors/internal/effects"
	"github.com/eliottraguin/area/server/internal/engine"
)

type messageAttempts struct{ pool *pgxpool.Pool }

func uncertainMessage() *engine.NodeError {
	return &engine.NodeError{Code: "message_outcome_unknown", Message: "Check the Slack channel before repeating this message", Permanent: true}
}

func rateLimitTimeout() *engine.NodeError {
	return &engine.NodeError{Code: "rate_limit_timeout", Message: "Slack rate limit exceeds the one-hour retry window", Permanent: true}
}

func (a messageAttempts) store() effects.Store {
	return effects.New(a.pool, "slack_message_attempts", "slack_rate_limit_windows")
}

func (a messageAttempts) reserve(ctx context.Context, run, node string) error {
	err := a.store().Reserve(ctx, run, node)
	switch {
	case errors.Is(err, effects.ErrAlreadyAttempted):
		return uncertainMessage()
	case errors.Is(err, effects.ErrWindowExpired):
		return rateLimitTimeout()
	default:
		return err
	}
}

func (a messageAttempts) release(ctx context.Context, run, node string) error {
	// A known refusal must remain retryable even if the job was cancelled.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.store().Release(cleanupCtx, run, node)
}

func (a messageAttempts) rateLimited(ctx context.Context, run, node string, delay time.Duration) error {
	if delay <= 0 {
		return &engine.NodeError{Code: "rate_limit_invalid", Message: "Slack returned an invalid retry delay", Permanent: true}
	}
	err := a.store().RateLimited(ctx, run, node, delay)
	if errors.Is(err, effects.ErrWindowExpired) {
		return rateLimitTimeout()
	}
	if err != nil {
		return err
	}
	return &engine.NodeError{Code: "rate_limited", Message: "Slack rate limit reached", RetryAfter: delay}
}
