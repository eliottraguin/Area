package engine

import (
	"context"
	"time"
)

// TriggerTraceKey carries opaque loop detection data between a trigger and
// reactions of the same service. It is not a public template output.
const TriggerTraceKey = "_area_trace"

// Reaction is one effect the engine asks a connector to perform.
type Reaction struct {
	// UserID owns the workflow: the connector uses this user's grant.
	UserID     string
	Service    string
	Capability string
	// Parameters have their references already replaced.
	Parameters map[string]any
	// IdempotencyKey is the same on every attempt of this node in this run.
	// A connector sends it to the provider when its API accepts one.
	IdempotencyKey string
	TriggerTrace   string
}

// Connector performs reactions.
type Connector interface {
	// React performs the effect, before ctx expires, and returns the outputs
	// that later nodes can read, as declared in the catalogue. Outputs are stored in the history:
	// they must never hold credentials.
	//
	// An error that the user can understand is a *NodeError. Any other error
	// is recorded as CodeReactionFailed, and only its type is logged: its text
	// could hold a secret.
	React(ctx context.Context, reaction Reaction) (map[string]any, error)
}

// Connectors sends each reaction to the connector of its service.
type Connectors map[string]Connector

// React implements Connector.
func (c Connectors) React(ctx context.Context, reaction Reaction) (map[string]any, error) {
	connector, ok := c[reaction.Service]
	if !ok {
		return nil, &NodeError{
			Code:      CodeReactionUnavailable,
			Message:   "This server cannot perform this reaction yet",
			Permanent: true,
		}
	}
	return connector.React(ctx, reaction)
}

// Slow is a connector whose calls may last longer than the default limit.
type Slow interface {
	Timeout() time.Duration
}

// timeout is the limit of one call to the connector of a service.
func (c Connectors) timeout(service string) time.Duration {
	if slow, ok := c[service].(Slow); ok {
		return slow.Timeout()
	}
	return reactionTimeout
}

// The codes of NodeError that the engine sets itself.
const (
	CodeMissingValue        = "missing_value"
	CodeInvalidValue        = "invalid_value"
	CodeReactionFailed      = "reaction_failed"
	CodeReactionUnavailable = "reaction_unavailable"
)

// NodeError says why a node failed. Code is a stable identifier that the
// clients translate and Message a short text without secrets.
type NodeError struct {
	Code    string
	Message string
	// Permanent means another attempt would fail the same way, so the run is
	// not retried.
	Permanent bool
	// RetryAfter postpones a provider-declared refusal without consuming
	// normal attempts. The connector must enforce a durable time limit.
	RetryAfter time.Duration
}

func (e *NodeError) Error() string { return e.Code + ": " + e.Message }
