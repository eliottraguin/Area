package workflows_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/workflows"
)

func trigger() workflows.Node {
	return workflows.Node{ID: "issue", Service: "github", Capability: "issue.opened",
		Parameters: map[string]any{"repository": "area/area"}}
}

func post(id, message string) workflows.Node {
	return workflows.Node{ID: id, Service: "slack", Capability: "message.post",
		Parameters: map[string]any{"channel": "#triage", "message": message}}
}

func comment(id string, number any) workflows.Node {
	return workflows.Node{ID: id, Service: "github", Capability: "issue.comment",
		Parameters: map[string]any{"repository": "area/area", "number": number, "body": "seen"}}
}

func chain(reactions ...workflows.Node) workflows.Definition {
	return workflows.Definition{Name: "Triage", Trigger: trigger(), Reactions: reactions}
}

func branching(then, otherwise []workflows.Node, reactions ...workflows.Node) workflows.Definition {
	d := chain(reactions...)
	d.Condition = &workflows.Condition{ID: "bug", Left: "{{ issue.title }}", Operator: "contains", Right: "bug", Then: then, Else: otherwise}
	return d
}

func TestValidate(t *testing.T) {
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		def  workflows.Definition
		want []workflows.Problem
	}{
		{name: "a trigger and one reaction", def: chain(post("notify", "New: {{ issue.title }}"))},
		{name: "a longer chain reusing earlier outputs", def: chain(
			post("first", "{{ issue.url }}"),
			post("second", "{{ first.message_id }} {{ issue.number }}"),
			comment("third", "{{ issue.number }}"),
		)},
		{name: "a condition with two branches", def: branching(
			[]workflows.Node{post("urgent", "{{ issue.title }}")},
			[]workflows.Node{post("calm", "{{ issue.title }}")},
			post("log", "seen"),
		)},
		{name: "a condition right after the trigger", def: branching(
			[]workflows.Node{post("urgent", "{{ issue.title }}")}, nil)},
		{name: "an empty else branch is allowed", def: branching(
			[]workflows.Node{post("urgent", "x")}, nil, post("log", "{{ issue.url }}"))},
		{name: "an empty then branch is allowed", def: branching(
			nil, []workflows.Node{post("calm", "x")})},
		{name: "a branch reuses an earlier node of its own branch", def: branching(
			[]workflows.Node{post("a", "x"), post("b", "{{ a.channel }}")},
			[]workflows.Node{post("c", "{{ log.message_id }}")},
			post("log", "seen"),
		)},

		{name: "no reaction and no condition", def: chain(), want: []workflows.Problem{
			{Code: "empty_workflow", Field: "reactions"}}},
		{name: "two empty branches", def: branching(nil, nil, post("log", "seen")), want: []workflows.Problem{
			{Code: "empty_branches", NodeID: "bug", Field: "then"}}},
		{name: "a blank name", def: func() workflows.Definition {
			d := chain(post("notify", "x"))
			d.Name = "  "
			return d
		}(), want: []workflows.Problem{{Code: "required", Field: "name"}}},
		{name: "a name that is too long", def: func() workflows.Definition {
			d := chain(post("notify", "x"))
			d.Name = strings.Repeat("é", 101)
			return d
		}(), want: []workflows.Problem{{Code: "too_long", Field: "name"}}},
		{name: "a name of 100 characters", def: func() workflows.Definition {
			d := chain(post("notify", "x"))
			d.Name = strings.Repeat("é", 100)
			return d
		}()},

		{name: "a repeated identifier", def: chain(post("issue", "x")), want: []workflows.Problem{
			{Code: "duplicate_id", NodeID: "issue", Field: "id"}}},
		{name: "the condition reuses an identifier", def: func() workflows.Definition {
			d := branching([]workflows.Node{post("a", "x")}, nil, post("bug", "x"))
			return d
		}(), want: []workflows.Problem{{Code: "duplicate_id", NodeID: "bug", Field: "id"}}},
		{name: "an invalid identifier", def: chain(post("Notify me", "x")), want: []workflows.Problem{
			{Code: "invalid_id", NodeID: "Notify me", Field: "id"}}},
		{name: "an identifier that is too long", def: chain(post(strings.Repeat("a", 51), "x")), want: []workflows.Problem{
			{Code: "too_long", NodeID: strings.Repeat("a", 51), Field: "id"}}},

		{name: "an unknown service", def: chain(workflows.Node{ID: "n", Service: "teams", Capability: "message.post"}),
			want: []workflows.Problem{{Code: "unknown_service", NodeID: "n", Field: "service_id"}}},
		{name: "an unknown capability", def: chain(workflows.Node{ID: "n", Service: "slack", Capability: "message.delete"}),
			want: []workflows.Problem{{Code: "unknown_capability", NodeID: "n", Field: "capability_id"}}},
		{name: "an Action used as a reaction", def: chain(workflows.Node{ID: "n", Service: "github", Capability: "issue.opened",
			Parameters: map[string]any{"repository": "area/area"}}),
			want: []workflows.Problem{{Code: "wrong_capability_kind", NodeID: "n", Field: "capability_id"}}},
		{name: "a REAction used as the trigger", def: workflows.Definition{Name: "w",
			Trigger:   workflows.Node{ID: "t", Service: "slack", Capability: "message.post"},
			Reactions: []workflows.Node{post("n", "x")}},
			want: []workflows.Problem{{Code: "wrong_capability_kind", NodeID: "t", Field: "capability_id"}}},

		{name: "a missing required parameter", def: chain(workflows.Node{ID: "n", Service: "slack", Capability: "message.post",
			Parameters: map[string]any{"channel": "c"}}),
			want: []workflows.Problem{{Code: "required", NodeID: "n", Field: "message"}}},
		{name: "a blank required parameter", def: chain(post("n", " ")),
			want: []workflows.Problem{{Code: "required", NodeID: "n", Field: "message"}}},
		{name: "an unknown parameter", def: chain(workflows.Node{ID: "n", Service: "slack", Capability: "message.post",
			Parameters: map[string]any{"channel": "c", "message": "m", "color": "red"}}),
			want: []workflows.Problem{{Code: "unknown_parameter", NodeID: "n", Field: "color"}}},
		{name: "a number where a text is expected", def: chain(workflows.Node{ID: "n", Service: "slack", Capability: "message.post",
			Parameters: map[string]any{"channel": 3, "message": "m"}}),
			want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "channel"}}},
		{name: "a fraction where an integer is expected", def: chain(comment("n", 1.5)),
			want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number"}}},
		{name: "a text where an integer is expected", def: chain(comment("n", "twelve")),
			want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number"}}},
		{name: "an integer", def: chain(comment("n", 12.0))},
		{name: "decimal integer", def: chain(comment("n", json.Number("42.0")))},
		{name: "integer exponent", def: chain(comment("n", json.Number("4.2e1")))},
		{name: "precise fraction", def: chain(comment("n", json.Number("1.0000000000000001"))), want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number"}}},
		{name: "integer overflow", def: chain(comment("n", json.Number("9223372036854775808"))), want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number"}}},
		{name: "an integer reference mixed with text", def: chain(comment("n", "#{{ issue.number }}")),
			want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number"}}},
		{name: "a text output where an integer is expected", def: chain(comment("n", "{{ issue.title }}")),
			want: []workflows.Problem{{Code: "invalid_type", NodeID: "n", Field: "number", Reference: "{{ issue.title }}"}}},

		{name: "a reference to an unknown node", def: chain(post("n", "{{ upload.file_id }}")),
			want: []workflows.Problem{{Code: "unknown_reference", NodeID: "n", Field: "message", Reference: "{{ upload.file_id }}"}}},
		{name: "a reference to an undeclared key", def: chain(post("n", "{{ issue.assignee }}")),
			want: []workflows.Problem{{Code: "unknown_reference", NodeID: "n", Field: "message", Reference: "{{ issue.assignee }}"}}},
		{name: "a reference to the node itself", def: chain(post("n", "{{ n.message_id }}")),
			want: []workflows.Problem{{Code: "forward_reference", NodeID: "n", Field: "message", Reference: "{{ n.message_id }}"}}},
		{name: "a reference to a later node", def: chain(post("a", "{{ b.message_id }}"), post("b", "x")),
			want: []workflows.Problem{{Code: "forward_reference", NodeID: "a", Field: "message", Reference: "{{ b.message_id }}"}}},
		{name: "a reference to a node of a branch from the main path", def: branching(
			[]workflows.Node{post("urgent", "x")}, nil, post("log", "{{ urgent.message_id }}")),
			want: []workflows.Problem{{Code: "forward_reference", NodeID: "log", Field: "message", Reference: "{{ urgent.message_id }}"}}},
		{name: "a reference to the other branch", def: branching(
			[]workflows.Node{post("upload", "x")},
			[]workflows.Node{post("notify", "{{ upload.message_id }}")}),
			want: []workflows.Problem{{Code: "unreachable_output", NodeID: "notify", Field: "message", Reference: "{{ upload.message_id }}"}}},
		{name: "a reference to the condition", def: branching(
			[]workflows.Node{post("a", "{{ bug.result }}")}, nil),
			want: []workflows.Problem{{Code: "unknown_reference", NodeID: "a", Field: "message", Reference: "{{ bug.result }}"}}},
		{name: "a malformed reference", def: chain(post("n", "{{ issue }}")),
			want: []workflows.Problem{{Code: "invalid_reference", NodeID: "n", Field: "message", Reference: "{{ issue }}"}}},
		{name: "an unclosed reference", def: chain(post("n", "{{ issue.title")),
			want: []workflows.Problem{{Code: "invalid_reference", NodeID: "n", Field: "message", Reference: "{{ issue.title"}}},
		{name: "the trigger cannot reuse an output", def: func() workflows.Definition {
			d := chain(post("n", "x"))
			d.Trigger.Parameters = map[string]any{"repository": "{{ n.channel }}"}
			return d
		}(), want: []workflows.Problem{{Code: "forward_reference", NodeID: "issue", Field: "repository", Reference: "{{ n.channel }}"}}},

		{name: "an unknown operator", def: func() workflows.Definition {
			d := branching([]workflows.Node{post("a", "x")}, nil)
			d.Condition.Operator = "matches"
			return d
		}(), want: []workflows.Problem{{Code: "invalid_operator", NodeID: "bug", Field: "operator"}}},
		{name: "a condition on a later output", def: func() workflows.Definition {
			d := branching([]workflows.Node{post("a", "x")}, nil)
			d.Condition.Right = "{{ a.message_id }}"
			return d
		}(), want: []workflows.Problem{{Code: "forward_reference", NodeID: "bug", Field: "right", Reference: "{{ a.message_id }}"}}},
		{name: "a condition without a left value", def: func() workflows.Definition {
			d := branching([]workflows.Node{post("a", "x")}, nil)
			d.Condition.Left = ""
			return d
		}(), want: []workflows.Problem{{Code: "required", NodeID: "bug", Field: "left"}}},

		{name: "a NUL character in the name", def: func() workflows.Definition {
			d := chain(post("n", "x"))
			d.Name = "tri\x00age"
			return d
		}(), want: []workflows.Problem{{Code: "invalid_character", Field: "name"}}},
		{name: "a NUL character in a text parameter", def: chain(post("n", "hello\x00")),
			want: []workflows.Problem{{Code: "invalid_character", NodeID: "n", Field: "message"}}},
		{name: "a NUL character in a condition operand", def: func() workflows.Definition {
			d := branching([]workflows.Node{post("a", "x")}, nil)
			d.Condition.Left = "{{ issue.title }}\x00"
			d.Condition.Right = "bu\x00g"
			return d
		}(), want: []workflows.Problem{
			{Code: "invalid_character", NodeID: "bug", Field: "left"},
			{Code: "invalid_character", NodeID: "bug", Field: "right"},
		}},

		{name: "every problem is reported, in workflow order", def: func() workflows.Definition {
			d := chain(post("a", "{{ nope.x }}"), workflows.Node{ID: "b", Service: "teams", Capability: "x"})
			d.Name = ""
			return d
		}(), want: []workflows.Problem{
			{Code: "required", Field: "name"},
			{Code: "unknown_reference", NodeID: "a", Field: "message", Reference: "{{ nope.x }}"},
			{Code: "unknown_service", NodeID: "b", Field: "service_id"},
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := workflows.Validate(tc.def, services)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("problems:\n got  %v\n want %v", got, tc.want)
			}
		})
	}
}

// Four reactions are not a structural maximum.
func TestValidateAcceptsLongChains(t *testing.T) {
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{4, 5, 6, 50} {
		t.Run(fmt.Sprint(count, " reactions"), func(t *testing.T) {
			reactions := make([]workflows.Node, count)
			for i := range reactions {
				message := "{{ issue.title }}"
				if i > 0 {
					message = fmt.Sprintf("{{ step%d.message_id }}", i-1)
				}
				reactions[i] = post(fmt.Sprintf("step%d", i), message)
			}
			if problems := workflows.Validate(chain(reactions...), services); len(problems) > 0 {
				t.Fatalf("problems: %v", problems)
			}
		})
	}
}
