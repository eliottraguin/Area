package gmail

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/api/googleapi"

	"github.com/eliottraguin/area/server/connectors/internal/effects"
	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

func unknownDelivery() error {
	return &engine.NodeError{Code: "message_outcome_unknown", Message: "Check Gmail Sent before repeating this email", Permanent: true}
}

func reservationError(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, effects.ErrAlreadyAttempted):
		return unknownDelivery()
	case errors.Is(err, effects.ErrWindowExpired):
		return &engine.NodeError{Code: "rate_limit_timeout", Message: "Gmail retry window expired", Permanent: true}
	case errors.As(err, &pgErr):
		// PostgreSQL messages and details can contain workflow data.
		slog.Error("Gmail send attempt storage failed", "sqlstate", pgErr.Code)
		if pgErr.Code == "42P01" {
			return &engine.NodeError{Code: "gmail_schema_missing", Message: "Gmail send tables are missing. Apply database migrations.", Permanent: true}
		}
		return err
	default:
		return err
	}
}

// Only explicit refusals are safe to retry. A lost response can hide a successful send.
func sendFailure(ctx context.Context, store effects.Store, run, node string, err error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var failure *engine.NodeError
	var response *googleapi.Error
	switch {
	case errors.As(err, &failure):
		if failure.Permanent {
			return failure
		}
		switch failure.Code {
		case oauthflow.CodeAccessRenewed, oauthflow.CodeAccessRefreshFailed, oauthflow.CodeAccessUnavailable:
			if releaseErr := store.Release(cleanup, run, node); releaseErr != nil {
				return reservationError(releaseErr)
			}
			return failure
		}
	case errors.As(err, &response):
		if response.Code == http.StatusForbidden {
			if refusal := forbidden(response); refusal.Code != "rate_limited" {
				return refusal
			}
		}
		if response.Code == http.StatusTooManyRequests || response.Code == http.StatusForbidden {
			delay := retryDelay(response.Header.Get("Retry-After"))
			if storeErr := store.RateLimited(cleanup, run, node, delay); storeErr != nil {
				return reservationError(storeErr)
			}
			return &engine.NodeError{Code: "rate_limited", Message: "Gmail rate limit reached", RetryAfter: delay}
		}
		if response.Code >= 400 && response.Code < 500 && response.Code != http.StatusRequestTimeout {
			return &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Gmail rejected the email", Permanent: true}
		}
	}
	return unknownDelivery()
}

// The persistent retry budget is one hour. Cap seconds before multiplying
// so a large Retry-After cannot overflow into a short delay.
func retryDelay(value string) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		if seconds > 3600 {
			return time.Hour + time.Second
		}
		return max(time.Second, time.Duration(seconds)*time.Second)
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(time.Second, time.Until(date))
	}
	return time.Minute
}
