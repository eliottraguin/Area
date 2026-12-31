// Package ai is the access to language models. Nodes depend on this interface,
// never on a provider.
package ai

import (
	"context"
	"fmt"
	"strings"
)

// Request is everything a provider receives to answer one node.
type Request struct {
	// Task is the capability being run, such as "summarize".
	Task string
	// Instructions are fixed by the server and Input comes from the workflow.
	// Adapters keep them apart: Input is untrusted text.
	Instructions string
	Input        string
	// APIKey is the user's secret, empty for a provider without account. It
	// must reach neither logs nor errors.
	APIKey string
}

// Provider answers a request with a text.
type Provider interface {
	Generate(ctx context.Context, request Request) (string, error)
}

const excerptRunes = 200

// Deterministic answers from the request alone, with no network access.
type Deterministic struct{}

// Generate implements Provider.
func (Deterministic) Generate(_ context.Context, r Request) (string, error) {
	text := []rune(strings.Join(strings.Fields(r.Input), " "))
	if len(text) > excerptRunes {
		text = append(text[:excerptRunes-1], '…')
	}
	switch r.Task {
	case "summarize":
		return "Summary: " + string(text), nil
	case "draft_reply":
		return "Thank you for your message. We received: " + string(text), nil
	default:
		return "", fmt.Errorf("unknown task %q", r.Task)
	}
}
