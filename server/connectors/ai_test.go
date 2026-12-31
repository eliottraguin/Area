package connectors_test

import (
	"context"
	"encoding/base64"
	"maps"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// environment has the grant encryption key every enabled provider needs.
func environment(values map[string]string) func(string) string {
	return func(key string) string {
		if value, set := values[key]; set || key != "AREA_OAUTH_TOKEN_KEY" {
			return value
		}
		return base64.StdEncoding.EncodeToString(make([]byte, 32))
	}
}

func TestEnabledCatalogue(t *testing.T) {
	ids := func(services []catalog.Service) []string {
		var out []string
		for _, s := range services {
			out = append(out, s.ID)
		}
		return out
	}
	compiled, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	none, err := connectors.EnabledCatalogue(environment(nil))
	if err != nil || len(none) != len(compiled) {
		t.Fatalf("no provider enabled: %v %v", ids(none), err)
	}
	two, err := connectors.EnabledCatalogue(environment(map[string]string{"AREA_AI_PROVIDERS": " ollama, claude ,ollama"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(two)[len(compiled):]; len(got) != 2 || got[0] != "ollama" || got[1] != "claude" {
		t.Fatalf("enabled providers = %v", got)
	}
	for _, bad := range []map[string]string{
		{"AREA_AI_PROVIDERS": "mistral"},
		{"AREA_AI_OFFLINE": "yes please"},
		{"AREA_AI_PROVIDERS": "claude", "AREA_OAUTH_TOKEN_KEY": ""},
	} {
		if _, err := connectors.WorkflowConfig(nil, environment(bad)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

type memoryStore map[string]engine.Checkpoint

func (m memoryStore) Checkpoints(context.Context, string) (map[string]engine.Checkpoint, error) {
	return maps.Clone(m), nil
}

func (m memoryStore) Save(_ context.Context, _ string, checkpoints ...engine.Checkpoint) error {
	for _, cp := range checkpoints {
		m[cp.NodeID] = cp
	}
	return nil
}

func summaryThenReply(reference string) workflows.Definition {
	return workflows.Definition{
		Name:    "triage",
		Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"},
		Reactions: []workflows.Node{
			{ID: "sum", Service: "ollama", Capability: "summarize", Parameters: map[string]any{"text": "{{ mail.body }}"}},
			{ID: "reply", Service: "claude", Capability: "draft_reply", Parameters: map[string]any{"text": reference}},
		},
	}
}

// Each node names its provider, and only its own output keys exist.
func TestAIOutputKeys(t *testing.T) {
	services, err := connectors.EnabledCatalogue(environment(map[string]string{"AREA_AI_PROVIDERS": "ollama,claude"}))
	if err != nil {
		t.Fatal(err)
	}
	if problems := workflows.Validate(summaryThenReply("{{ sum.summary }}"), services); len(problems) != 0 {
		t.Fatal(problems)
	}
	problems := workflows.Validate(summaryThenReply("{{ sum.draft }}"), services)
	if len(problems) != 1 || problems[0].Code != workflows.CodeUnknownReference {
		t.Fatalf("undeclared key: %v", problems)
	}
}

func TestOfflineAIWorkflowIsRepeatable(t *testing.T) {
	cfg, err := connectors.WorkflowConfig(nil, environment(map[string]string{
		"AREA_AI_PROVIDERS": "ollama,claude", "AREA_AI_OFFLINE": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	run := func() (string, string) {
		store := memoryStore{}
		x := engine.Execution{RunID: "run", UserID: "user", Definition: summaryThenReply("{{ sum.summary }}"),
			Event: map[string]any{"body": "The  sign-in button\ndoes nothing."}}
		e := engine.Engine{Services: cfg.Services, Connector: cfg.Connector, Store: store}
		if err := e.Execute(t.Context(), x); err != nil {
			t.Fatal(err)
		}
		summary, _ := store["sum"].Output["summary"].(string)
		draft, _ := store["reply"].Output["draft"].(string)
		return summary, draft
	}
	summary, draft := run()
	if summary == "" || draft == "" || summary == draft {
		t.Fatalf("outputs: %q %q", summary, draft)
	}
	if s, d := run(); s != summary || d != draft {
		t.Fatalf("second run differs: %q %q", s, d)
	}
}

func TestAIProviderConfiguration(t *testing.T) {
	for _, values := range []map[string]string{
		{"AREA_AI_PROVIDERS": "openai"},
		{"AREA_AI_PROVIDERS": "gemini"},
		{"AREA_AI_PROVIDERS": "ollama", "AREA_AI_OLLAMA_MODEL": "m"},
		{"AREA_AI_PROVIDERS": "ollama", "AREA_AI_OLLAMA_URL": "http://ollama:11434"},
		{"AREA_AI_PROVIDERS": "ollama", "AREA_AI_OLLAMA_MODEL": "m", "AREA_AI_OLLAMA_URL": "ollama:11434"},
	} {
		if _, err := connectors.WorkflowConfig(nil, environment(values)); err == nil {
			t.Errorf("%v was accepted", values)
		}
	}
	cfg, err := connectors.WorkflowConfig(nil, environment(map[string]string{
		"AREA_AI_PROVIDERS": "ollama", "AREA_AI_OLLAMA_MODEL": "m", "AREA_AI_OLLAMA_URL": "http://ollama:11434",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Connector.(engine.Connectors)["ollama"] == nil {
		t.Fatal("ollama has no adapter")
	}
}

func TestClaudeNeedsNoConfiguration(t *testing.T) {
	cfg, err := connectors.WorkflowConfig(nil, environment(map[string]string{"AREA_AI_PROVIDERS": "claude"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Connector.(engine.Connectors)["claude"] == nil {
		t.Fatal("claude has no adapter")
	}
}
