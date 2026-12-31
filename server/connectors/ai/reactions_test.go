package ai_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/connectors/ai"
	model "github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/connections"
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

type failing struct{ err error }

func (f failing) Generate(_ context.Context, r model.Request) (string, error) {
	if r.APIKey != "sk-owner" {
		return "", errors.New("wrong key")
	}
	return "", f.err
}

func TestReactionUsesTheOwnersKeyAndReportsFailures(t *testing.T) {
	key := func(_ context.Context, userID string) (string, error) {
		if userID != "owner" {
			return "", connections.ErrConnectionNotFound
		}
		return "sk-owner", nil
	}
	reaction := engine.Reaction{UserID: "owner", Capability: "summarize", Parameters: map[string]any{"text": "bug"}}
	for failure, permanent := range map[model.Failure]bool{
		model.KeyRejected: true, model.BadRequest: true, model.Refused: true, model.Truncated: true,
		model.RateLimited: false, model.Unavailable: false,
	} {
		_, err := ai.Reactions{Provider: failing{failure}, Key: key}.React(t.Context(), reaction)
		var node *engine.NodeError
		if !errors.As(err, &node) || node.Permanent != permanent || !strings.Contains(node.Message, string(failure)) {
			t.Errorf("%s: %v", failure, err)
		}
	}
	reaction.UserID = "other"
	_, err := ai.Reactions{Provider: failing{}, Key: key}.React(t.Context(), reaction)
	var node *engine.NodeError
	if !errors.As(err, &node) || !node.Permanent {
		t.Fatal("a user without connection reached the provider:", err)
	}
}

type memoryCache map[string]string

func (m memoryCache) Get(_ context.Context, userID string, key []byte) (string, bool, error) {
	answer, found := m[userID+string(key)]
	return answer, found, nil
}

func (m memoryCache) Put(_ context.Context, userID string, key []byte, answer string) error {
	m[userID+string(key)] = answer
	return nil
}

type brokenCache struct{}

func (brokenCache) Get(context.Context, string, []byte) (string, bool, error) {
	return "", false, errors.New("down")
}

func (brokenCache) Put(context.Context, string, []byte, string) error { return errors.New("down") }

func TestReactionServesRepeatedWorkFromCache(t *testing.T) {
	model := &provider{answer: "short"}
	connector := ai.Reactions{Provider: model, Service: "claude", Model: "m", Cache: memoryCache{}}
	react := func(userID, capability, text string) {
		t.Helper()
		out, err := connector.React(t.Context(), engine.Reaction{UserID: userID, Capability: capability, Parameters: map[string]any{"text": text}})
		if err != nil || len(out) != 1 {
			t.Fatal(out, err)
		}
	}
	react("a", "summarize", "bug")
	react("a", "summarize", "bug")
	if len(model.requests) != 1 {
		t.Fatal("repeated work called the model", len(model.requests))
	}
	react("b", "summarize", "bug")
	react("a", "draft_reply", "bug")
	react("a", "summarize", "another bug")
	if len(model.requests) != 4 {
		t.Fatal("other work was served from the cache", len(model.requests))
	}
	// An answer already paid for is not lost when the cache fails.
	connector.Cache = brokenCache{}
	react("a", "summarize", "bug")
}
