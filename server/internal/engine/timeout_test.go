package engine

import (
	"context"
	"testing"
	"time"
)

type deadlineConnector struct{ left *time.Duration }

func (c deadlineConnector) React(ctx context.Context, _ Reaction) (map[string]any, error) {
	deadline, _ := ctx.Deadline()
	*c.left = time.Until(deadline)
	return nil, nil
}

type slowConnector struct{ deadlineConnector }

func (slowConnector) Timeout() time.Duration { return time.Hour }

func TestSlowConnectorGetsItsOwnLimit(t *testing.T) {
	var left time.Duration
	r := &run{Engine: Engine{Connector: Connectors{
		"quick": deadlineConnector{&left},
		"slow":  slowConnector{deadlineConnector{&left}},
	}}}
	for service, want := range map[string]time.Duration{"quick": reactionTimeout, "slow": time.Hour} {
		if _, err := r.react(t.Context(), Reaction{Service: service}); err != nil {
			t.Fatal(err)
		}
		if left > want || left < want-time.Second {
			t.Errorf("%s: %s left, want %s", service, left, want)
		}
	}
}
