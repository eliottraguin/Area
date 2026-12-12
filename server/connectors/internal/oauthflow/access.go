package oauthflow

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
)

// Access is scoped to one service. Tokens never enter workflow parameters,
// outputs, River arguments or provider error messages.
type Access struct {
	Pool      *pgxpool.Pool
	Key       [32]byte
	Service   string
	Host      string
	Refresher connections.TokenRefresher
}

type Authorized struct {
	access Access
	owner  string
	token  string
}

// NewHTTPClient binds a provider client to the owner's grant and preserves
// destination validation, rejected-token handling and redirect protection.
func NewHTTPClient(ctx context.Context, access Access, owner string) (*http.Client, error) {
	authorized, err := access.Authorize(ctx, owner)
	if err != nil {
		return nil, err
	}
	client := Client(ctx)
	client.Transport = authorizedTransport{authorized}
	return client, nil
}

type authorizedTransport struct{ authorized *Authorized }

func (t authorizedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.authorized.Do(req.Clone(req.Context()))
}

// Authorize binds the request sender to the owner's grant.
// Resolve access before reserving any external side effect.
func (a Access) Authorize(ctx context.Context, owner string) (*Authorized, error) {
	if a.Refresher == nil {
		return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Service is not configured", Permanent: true}
	}
	token, err := connections.AccessToken(ctx, a.Pool, a.Key, owner, a.Service, a.Refresher)
	if err != nil {
		if errors.Is(err, connections.ErrConnectionNotFound) || errors.Is(err, connections.ErrReconnectRequired) {
			return nil, reconnect()
		}
		return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not load service access"}
	}
	return &Authorized{access: a, owner: owner, token: token.AccessToken}, nil
}

func (c *Authorized) Do(req *http.Request) (*http.Response, error) {
	a := c.access
	if req.URL.Scheme != "https" || req.URL.Host != a.Host || req.URL.User != nil || req.Host != a.Host {
		return nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Invalid service destination", Permanent: true}
	}
	ctx := req.Context()
	req.Header.Set("Authorization", "Bearer "+c.token)
	// #nosec G704 -- HTTPS origin checked against the connector constant above. Client rejects redirects.
	res, err := Client(ctx).Do(req)
	if err != nil {
		return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Service request failed"}
	}
	if res.StatusCode == http.StatusUnauthorized {
		_ = res.Body.Close()
		if err := connections.RejectToken(ctx, a.Pool, a.Key, c.owner, a.Service, c.token); err != nil {
			return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "Could not record rejected access"}
		}
		return nil, reconnect()
	}
	return res, nil
}

func reconnect() error {
	return &engine.NodeError{Code: "reconnect_required", Message: "Reconnect the service", Permanent: true}
}
