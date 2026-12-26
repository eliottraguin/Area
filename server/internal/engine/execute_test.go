package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/connectors"
	githubconnector "github.com/eliottraguin/area/server/connectors/github"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// memory is a Store without a database.
type memory map[string]engine.Checkpoint

func (m memory) Checkpoints(context.Context, string) (map[string]engine.Checkpoint, error) {
	return maps.Clone(m), nil
}

func (m memory) Save(_ context.Context, _ string, checkpoints ...engine.Checkpoint) error {
	for _, cp := range checkpoints {
		if m[cp.NodeID].Status != engine.StatusSucceeded {
			m[cp.NodeID] = cp
		}
	}
	return nil
}

// trace lists the nodes in order: status, attempts and branch or error code.
func (m memory) trace() string {
	checkpoints := slices.SortedFunc(maps.Values(m), func(a, b engine.Checkpoint) int { return a.Position - b.Position })
	lines := make([]string, len(checkpoints))
	for i, cp := range checkpoints {
		lines[i] = fmt.Sprintf("%s %s %d", cp.NodeID, cp.Status, cp.Attempts)
		if cp.Branch != "" {
			lines[i] += " " + cp.Branch
		}
		if cp.Error != nil {
			lines[i] += " " + cp.Error.Code
		}
	}
	return strings.Join(lines, "\n")
}

// provider is a fake connector. It records every effect it performs, and
// fails the next call of a capability when told to.
type provider struct {
	effects []engine.Reaction
	fail    map[string]error
	outputs map[string]map[string]any
}

func newProvider() *provider {
	return &provider{
		fail: map[string]error{},
		outputs: map[string]map[string]any{
			"issue.create": {"number": 12, "title": "Bug on the sign-in page", "url": "https://example.test/issues/12"},
			"message.post": {"message_id": "m1", "channel": "triage"},
		},
	}
}

func (p *provider) React(_ context.Context, r engine.Reaction) (map[string]any, error) {
	if err := p.fail[r.Capability]; err != nil {
		delete(p.fail, r.Capability)
		return nil, err
	}
	p.effects = append(p.effects, r)
	return p.outputs[r.Capability], nil
}

// bugWorkflow is the MVP workflow, with a message on the other branch too.
func bugWorkflow() workflows.Definition {
	message := func(id, text string) workflows.Node {
		return workflows.Node{ID: id, Service: "slack", Capability: "message.post",
			Parameters: map[string]any{"channel": "triage", "message": text}}
	}
	return workflows.Definition{
		Name:    "Bug mails",
		Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"},
		Condition: &workflows.Condition{
			ID: "is_bug", Left: "{{ mail.subject }} {{ mail.body }}", Operator: "contains_word", Right: "bug",
			Then: []workflows.Node{
				{ID: "issue", Service: "github", Capability: "issue.create",
					Parameters: map[string]any{"repository": "ada/triage", "title": "{{ mail.subject }}"}},
				message("notify", "New bug: {{ issue.url }}"),
			},
			Else: []workflows.Node{message("ignored", "Not a bug: {{ mail.subject }}")},
		},
	}
}

func newEngine(t *testing.T, store engine.Store, connector engine.Connector) engine.Engine {
	t.Helper()
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2027, 1, 6, 12, 0, 0, 0, time.UTC)
	return engine.Engine{Services: services, Connector: connector, Store: store, Now: func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}}
}

func execution(def workflows.Definition, subject string) engine.Execution {
	return engine.Execution{
		RunID: "run-1", UserID: "ada", Definition: def,
		Event: map[string]any{"subject": subject, "body": "The form does not answer."},
	}
}

func messages(effects []engine.Reaction) []string {
	var out []string
	for _, e := range effects {
		if m, ok := e.Parameters["message"].(string); ok {
			out = append(out, m)
		}
	}
	return out
}

func code(t *testing.T, err error) string {
	t.Helper()
	var failure *engine.NodeError
	if !errors.As(err, &failure) {
		t.Fatalf("error = %v, want a *NodeError", err)
	}
	return failure.Code
}

func TestBothBranches(t *testing.T) {
	for name, tc := range map[string]struct {
		subject, trace, message string
		effects                 int
	}{
		"true": {
			subject: "Bug on the sign-in page",
			trace: `mail succeeded 1
is_bug succeeded 1 then
issue succeeded 1
notify succeeded 1
ignored skipped 0`,
			message: "New bug: https://example.test/issues/12",
			effects: 2,
		},
		"false": {
			subject: "Debug logs",
			trace: `mail succeeded 1
is_bug succeeded 1 else
issue skipped 0
notify skipped 0
ignored succeeded 1`,
			message: "Not a bug: Debug logs",
			effects: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, connector := memory{}, newProvider()
			if err := newEngine(t, store, connector).Execute(t.Context(), execution(bugWorkflow(), tc.subject)); err != nil {
				t.Fatal(err)
			}
			t.Logf("trace:\n%s", store.trace())
			if got := store.trace(); got != tc.trace {
				t.Errorf("trace:\n%s\nwant:\n%s", got, tc.trace)
			}
			if got := messages(connector.effects); len(connector.effects) != tc.effects || !slices.Equal(got, []string{tc.message}) {
				t.Errorf("effects = %d, messages = %q; want %d, %q", len(connector.effects), got, tc.effects, tc.message)
			}
		})
	}
}

func TestLinearChainKeepsItsOrder(t *testing.T) {
	def := workflows.Definition{Trigger: workflows.Node{ID: "mail", Service: "gmail", Capability: "message.received"}}
	for i := range 5 {
		text := "{{ mail.subject }}"
		if i > 0 {
			text = fmt.Sprintf("%d after {{ step%d.message_id }}", i, i-1)
		}
		def.Reactions = append(def.Reactions, workflows.Node{ID: fmt.Sprintf("step%d", i), Service: "slack",
			Capability: "message.post", Parameters: map[string]any{"channel": "c", "message": text}})
	}
	store, connector := memory{}, newProvider()
	if err := newEngine(t, store, connector).Execute(t.Context(), execution(def, "Hello")); err != nil {
		t.Fatal(err)
	}
	want := []string{"Hello", "1 after m1", "2 after m1", "3 after m1", "4 after m1"}
	if got := messages(connector.effects); !slices.Equal(got, want) {
		t.Fatalf("messages = %q, want %q", got, want)
	}
}

func TestMissingValueFailsBeforeTheEffect(t *testing.T) {
	for name, output := range map[string]map[string]any{
		"absent": {"number": 12},
		"null":   {"number": 12, "url": nil},
	} {
		t.Run(name, func(t *testing.T) {
			store, connector := memory{}, newProvider()
			connector.outputs["issue.create"] = output
			err := newEngine(t, store, connector).Execute(t.Context(), execution(bugWorkflow(), "Bug"))
			if got := code(t, err); got != engine.CodeMissingValue {
				t.Fatalf("code = %s", got)
			}
			if len(connector.effects) != 1 {
				t.Fatalf("effects = %d, want only the issue: no message without its link", len(connector.effects))
			}
			failure := store["notify"].Error
			want := "The field message needs {{ issue.url }}, which has no value"
			if failure == nil || failure.Message != want || !failure.Permanent {
				t.Fatalf("checkpoint error = %+v", failure)
			}
		})
	}
}

func TestMissingValueInTheCondition(t *testing.T) {
	store, connector := memory{}, newProvider()
	x := execution(bugWorkflow(), "Bug")
	delete(x.Event, "body")
	err := newEngine(t, store, connector).Execute(t.Context(), x)
	if got := code(t, err); got != engine.CodeMissingValue || len(connector.effects) != 0 {
		t.Fatalf("code = %s, effects = %d", got, len(connector.effects))
	}
}

// A reaction that fails once after another one succeeded: the retry resumes at
// the failed node, with the same effect key, and repeats nothing.
func TestRetryResumesAfterTheLastCheckpoint(t *testing.T) {
	store, connector := memory{}, newProvider()
	connector.fail["message.post"] = errors.New("dial tcp: i/o timeout, token=secret")
	e := newEngine(t, store, connector)
	x := execution(bugWorkflow(), "Bug on the sign-in page")

	err := e.Execute(t.Context(), x)
	if got := code(t, err); got != engine.CodeReactionFailed {
		t.Fatalf("code = %s", got)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("the error of the connector leaked: %v", err)
	}
	t.Logf("first attempt, %d effect(s) performed:\n%s", len(connector.effects), store.trace())
	if len(connector.effects) != 1 {
		t.Fatalf("effects = %d, want 1", len(connector.effects))
	}

	if err := e.Execute(t.Context(), x); err != nil {
		t.Fatal(err)
	}
	t.Logf("retry, %d effect(s) performed:\n%s", len(connector.effects), store.trace())
	want := `mail succeeded 1
is_bug succeeded 1 then
issue succeeded 1
notify succeeded 2
ignored skipped 0`
	if got := store.trace(); got != want {
		t.Errorf("trace:\n%s\nwant:\n%s", got, want)
	}
	var keys []string
	for _, effect := range connector.effects {
		keys = append(keys, effect.IdempotencyKey)
	}
	if !slices.Equal(keys, []string{"run-1:issue", "run-1:notify"}) {
		t.Errorf("effect keys = %q", keys)
	}
}

// connectorFunc is a Connector made of a function.
type connectorFunc func(context.Context, engine.Reaction) (map[string]any, error)

func (f connectorFunc) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	return f(ctx, r)
}

// Each call has its own time limit, and a failure leaves a log that names the
// node without the text of the error.
func TestReactionIsBoundedAndItsFailureLogged(t *testing.T) {
	var logs bytes.Buffer
	var left time.Duration
	e := newEngine(t, memory{}, connectorFunc(func(ctx context.Context, _ engine.Reaction) (map[string]any, error) {
		if deadline, ok := ctx.Deadline(); ok {
			left = time.Until(deadline)
		}
		return nil, fmt.Errorf("token=secret: %w", context.DeadlineExceeded)
	}))
	e.Logger = slog.New(slog.NewTextHandler(&logs, nil))

	if err := e.Execute(t.Context(), execution(bugWorkflow(), "Bug")); err == nil {
		t.Fatal("want a failure")
	}
	if left <= 0 || left > 30*time.Second {
		t.Errorf("time left for the call = %s, want at most 30s", left)
	}
	for _, want := range []string{"run_id=run-1", "node_id=issue", "timed_out=true"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log misses %s: %s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "secret") {
		t.Errorf("the error of the connector leaked: %s", logs.String())
	}
}

func TestParametersKeepTheirType(t *testing.T) {
	def := workflows.Definition{
		Trigger: workflows.Node{ID: "opened", Service: "github", Capability: "issue.opened"},
		Reactions: []workflows.Node{{ID: "reply", Service: "github", Capability: "issue.comment", Parameters: map[string]any{
			"repository": "ada/triage", "number": "{{ opened.number }}", "body": "{{ opened.number }}",
		}}},
	}
	connector := newProvider()
	x := engine.Execution{RunID: "run-1", Definition: def, Event: map[string]any{"number": 9007199254740993}}
	if err := newEngine(t, memory{}, connector).Execute(t.Context(), x); err != nil {
		t.Fatal(err)
	}
	got := connector.effects[0].Parameters
	if got["number"] != json.Number("9007199254740993") || got["body"] != "9007199254740993" {
		t.Fatalf("parameters = %#v", got)
	}
}

func TestUnknownConnector(t *testing.T) {
	store := memory{}
	err := newEngine(t, store, engine.Connectors{}).Execute(t.Context(), execution(bugWorkflow(), "Bug"))
	if got := code(t, err); got != engine.CodeReactionUnavailable {
		t.Fatalf("code = %s", got)
	}
}

func TestInvalidMessageEncodingFailsTriggerBeforeEffects(t *testing.T) {
	store := memory{}
	connector := newProvider()
	run := execution(bugWorkflow(), "unused")
	run.Event = map[string]any{"_area_trigger_error": "invalid_message_encoding"}
	err := newEngine(t, store, connector).Execute(t.Context(), run)
	var failure *engine.NodeError
	if !errors.As(err, &failure) || failure.Code != "invalid_message_encoding" || !failure.Permanent || len(connector.effects) != 0 {
		t.Fatalf("failure=%v, effects=%d", err, len(connector.effects))
	}
}

func TestTriggerTraceStaysWithItsService(t *testing.T) {
	def := bugWorkflow()
	def.Condition.Then = append(def.Condition.Then, workflows.Node{
		ID: "reply", Service: "gmail", Capability: "mail.response",
		Parameters: map[string]any{"message_id": "mail-id", "body": "{{ issue.url }}"},
	})
	x := execution(def, "bug")
	x.Event[engine.TriggerTraceKey] = "opaque"
	receiver := newProvider()
	if err := newEngine(t, memory{}, receiver).Execute(t.Context(), x); err != nil {
		t.Fatal(err)
	}
	if len(receiver.effects) != 3 || receiver.effects[0].TriggerTrace != "" ||
		receiver.effects[1].TriggerTrace != "" || receiver.effects[2].TriggerTrace != "opaque" {
		t.Fatal("only the Gmail reaction should inherit the trace")
	}
}

// A template can pass validation but render to whitespace; no external effect is sent.
func TestEmptyRenderedGitHubComment(t *testing.T) {
	store := memory{}
	def := workflows.Definition{Name: "w", Trigger: workflows.Node{ID: "issue", Service: "github", Capability: "issue.opened"}, Reactions: []workflows.Node{{ID: "comment", Service: "github", Capability: "issue.comment", Parameters: map[string]any{"repository": "org/repo", "number": 42, "body": "{{ issue.title }}"}}}}
	x := engine.Execution{RunID: "run-1", UserID: "user", Definition: def, Event: map[string]any{"title": "\u00a0\u2003"}}
	err := newEngine(t, store, githubconnector.Reactions{}).Execute(t.Context(), x)
	if got := code(t, err); got != engine.CodeInvalidValue {
		t.Fatalf("got %s, want invalid_value", got)
	}
	if cp := store["comment"]; cp.Error == nil || !cp.Error.Permanent {
		t.Fatalf("checkpoint: %+v", cp)
	}
}
