package ai_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/connectors/ai"
	model "github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/engine"
)

type provider struct {
	requests []model.Request
	answer   string
	err      error
}

func (p *provider) Generate(_ context.Context, r model.Request) (string, error) {
	p.requests = append(p.requests, r)
	return p.answer, p.err
}

func TestReactions(t *testing.T) {
	p := &provider{answer: "done"}
	for capability, output := range map[string]string{"summarize": "summary", "draft_reply": "draft"} {
		out, err := ai.Reactions{Provider: p}.React(t.Context(), engine.Reaction{Capability: capability, Parameters: map[string]any{"text": "report"}})
		if err != nil || len(out) != 1 || out[output] != "done" {
			t.Fatalf("%s: %v %v", capability, out, err)
		}
		request := p.requests[len(p.requests)-1]
		if request.Task != capability || request.Input != "report" || request.Instructions == "" || strings.Contains(request.Instructions, "report\n") {
			t.Fatalf("request: %+v", request)
		}
	}
}

func TestRefusedReactions(t *testing.T) {
	p := &provider{answer: "done"}
	for _, r := range []engine.Reaction{
		{Capability: "summarize", Parameters: map[string]any{"text": " \u00a0\n"}},
		{Capability: "summarize", Parameters: map[string]any{"text": 4}},
		{Capability: "translate", Parameters: map[string]any{"text": "report"}},
	} {
		_, err := ai.Reactions{Provider: p}.React(t.Context(), r)
		var failure *engine.NodeError
		if !errors.As(err, &failure) || !failure.Permanent {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if len(p.requests) != 0 {
		t.Fatal("a refused node reached the provider")
	}
	p.answer = "  "
	if _, err := (ai.Reactions{Provider: p}).React(t.Context(), engine.Reaction{Capability: "summarize", Parameters: map[string]any{"text": "report"}}); err == nil {
		t.Fatal("empty answer accepted")
	}
}
