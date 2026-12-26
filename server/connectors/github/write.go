package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

// write reserves a run step before sending. Only an explicit refusal or
// failure before delivery permits a retry, even after cancellation.
func write[T any](ctx context.Context, c Reactions, r engine.Reaction, uncertain func() error,
	send func(*ghapi.Client) (*T, *ghapi.Response, error), output func(*T) (map[string]any, error)) (map[string]any, error) {
	api, err := newClient(ctx, c.Access, r.UserID)
	if err != nil {
		return nil, err
	}
	run, node, ok := strings.Cut(r.IdempotencyKey, ":")
	if !ok || run == "" || node == "" {
		return nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Missing workflow step identifier", Permanent: true}
	}
	attempts := issueAttempts{pool: c.Access.Pool, uncertain: uncertain}
	if err := attempts.reserve(ctx, run, node); err != nil {
		return nil, err
	}
	receipt, res, err := send(api)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var failure *engine.NodeError
	if errors.As(err, &failure) && (failure.Code == oauthflow.CodeAccessRenewed || failure.Code == oauthflow.CodeAccessRefreshFailed || failure.Code == oauthflow.CodeAccessUnavailable) {
		if dbErr := attempts.release(cleanup, run, node); dbErr != nil {
			return nil, dbErr
		}
		return nil, failure
	}
	if errors.As(err, &failure) && failure.Permanent {
		return nil, failure
	}
	if limit := rateLimit(res, err); limit != nil {
		if limit.Permanent {
			return nil, limit
		}
		return nil, attempts.rateLimited(cleanup, run, node, limit)
	}
	if failure := writeError(res, err, uncertain); failure != nil {
		return nil, failure
	}
	return output(receipt)
}

// Only a decoded 201 confirms creation. Another 2xx may still have
// applied the write, so keep its reservation and ask for verification.
func writeError(res *ghapi.Response, err error, uncertain func() error) error {
	if res == nil || res.Response == nil {
		return uncertain()
	}
	status := res.StatusCode
	switch {
	case status == http.StatusCreated && err == nil:
		return nil
	case status >= 200 && status < 300, status == http.StatusRequestTimeout, status >= 500:
		return uncertain()
	default:
		return refusal(status)
	}
}
