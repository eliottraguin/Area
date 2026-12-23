package github

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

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
func (a issueAttempts) rateLimited(ctx context.Context, run, node string, header http.Header) error {
	delay, err := retryDelay(header)
	if err != nil {
		return err
	}
	err = a.store().RateLimited(ctx, run, node, delay)
	if errors.Is(err, effects.ErrWindowExpired) {
		return rateLimitTimeout()
	}
	if err != nil {
		return err
	}
	return &engine.NodeError{Code: "rate_limited", Message: "GitHub rate limit reached", RetryAfter: delay}
}

func retryDelay(header http.Header) (time.Duration, error) {
	delay := time.Minute
	if value := header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
			// Saturate before converting provider seconds to nanoseconds.
			if seconds > int64(time.Duration(1<<63-1)/time.Second) {
				delay = time.Duration(1<<63 - 1)
			} else {
				delay = time.Duration(seconds) * time.Second
			}
		} else if date, err := http.ParseTime(value); err == nil {
			delay = time.Until(date)
		} else {
			return 0, &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	} else if value := header.Get("X-RateLimit-Reset"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
			delay = time.Until(time.Unix(seconds, 0))
		} else {
			return 0, &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	}
	if delay < time.Second {
		delay = time.Second
	}
	return delay, nil
}
