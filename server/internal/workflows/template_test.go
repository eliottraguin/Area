package workflows_test

import (
	"reflect"
	"testing"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/workflows"
)

func shared() workflows.Definition {
	return workflows.Definition{
		Name: "triage",
		Trigger: workflows.Node{ID: "issue", Service: "github", Capability: "issue.opened",
			Parameters: map[string]any{"repository": "ada/private"}},
		Reactions: []workflows.Node{{ID: "reply", Service: "github", Capability: "issue.comment",
			Parameters: map[string]any{"repository": "{{ issue.repository }}", "number": "{{ issue.number }}", "body": "seen"}}},
		Condition: &workflows.Condition{ID: "urgent", Left: "{{ issue.title }}", Operator: "contains", Right: "urgent",
			Then: []workflows.Node{{ID: "notify", Service: "slack", Capability: "message.post",
				Parameters: map[string]any{"channel": "#ada", "message": "{{ issue.url }}"}}},
			Else: []workflows.Node{}},
	}
}

func templates(t *testing.T) *workflows.Store {
	t.Helper()
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	return workflows.NewStore(nil, services)
}

func TestDetachLeavesOutAccountValues(t *testing.T) {
	store := templates(t)
	original := shared()
	template, slots := store.Detach(original)

	want := []workflows.Slot{{NodeID: "issue", Name: "repository"}, {NodeID: "notify", Name: "channel"}}
	if !reflect.DeepEqual(slots, want) {
		t.Fatalf("slots = %v, want %v", slots, want)
	}
	if _, ok := template.Trigger.Parameters["repository"]; ok {
		t.Error("the repository of the owner stays in the template")
	}
	if got := template.Reactions[0].Parameters["repository"]; got != "{{ issue.repository }}" {
		t.Errorf("a reference was removed: %v", got)
	}
	if !reflect.DeepEqual(original, shared()) {
		t.Error("Detach changed the definition it was given")
	}
	if got := template.Services(); !reflect.DeepEqual(got, []string{"github", "slack"}) {
		t.Errorf("services = %v", got)
	}
}

func TestSlackMessageTrigger(t *testing.T) {
	services, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	def := workflows.Definition{
		Name: "Acknowledge a report",
		Trigger: workflows.Node{ID: "report", Service: "slack", Capability: "message.posted",
			Parameters: map[string]any{"channel": "C123"}},
		Reactions: []workflows.Node{{ID: "ack", Service: "slack", Capability: "message.post",
			Parameters: map[string]any{"channel": "{{ report.channel }}", "message": "{{ report.user }} {{ report.message_id }} {{ report.text }}"}}},
	}
	if problems := workflows.Validate(def, services); len(problems) > 0 {
		t.Fatal(problems)
	}
	template, slots := templates(t).Detach(def)
	if len(slots) != 1 || slots[0] != (workflows.Slot{NodeID: "report", Name: "channel"}) ||
		len(template.Trigger.Parameters) != 0 || template.Reactions[0].Parameters["channel"] != "{{ report.channel }}" {
		t.Fatal("only the owner's channel ID should be detached")
	}
	for _, tc := range []struct {
		channel any
		code    string
	}{
		{nil, workflows.CodeRequired},
		{" ", workflows.CodeRequired},
		{123, workflows.CodeInvalidType},
		{"#general", workflows.CodeInvalidFormat},
		{"D123", workflows.CodeInvalidFormat},
		{"{{ ack.channel }}", workflows.CodeForwardReference},
	} {
		def.Trigger.Parameters["channel"] = tc.channel
		problems := workflows.Validate(def, services)
		if len(problems) != 1 || problems[0].Field != "channel" || problems[0].Code != tc.code {
			t.Errorf("channel %v: got %v, want %s", tc.channel, problems, tc.code)
		}
	}
}
