package engine

import "context"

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
}

// Connector performs reactions.
type Connector interface {
	// React performs the effect and returns the outputs that later nodes can
	// read, as declared in the catalogue. Outputs are stored in the history:
	// they must never hold credentials.
	//
	// An error that the user can understand is a *NodeError. Any other error
	// is recorded as CodeReactionFailed, without its text, which could hold a
	// secret.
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

// The codes of NodeError that the engine sets itself.
const (
	CodeMissingValue        = "missing_value"
	CodeInvalidValue        = "invalid_value"
	CodeReactionFailed      = "reaction_failed"
	CodeReactionUnavailable = "reaction_unavailable"
	CodeDefinitionChanged   = "definition_changed"
)

// NodeError says why a node failed. Code is a stable identifier that the
// clients translate and Message a short text without secrets.
type NodeError struct {
	Code    string
	Message string
	// Permanent means another attempt would fail the same way, so the run is
	// not retried.
	Permanent bool
}

func (e *NodeError) Error() string { return e.Code + ": " + e.Message }
