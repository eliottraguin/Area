package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/eliottraguin/area/server/internal/api"
)

const trigger = `"trigger":{"id":"mail","service_id":"gmail","capability_id":"message.received","parameters":{}}`

const reaction = `{"id":"notify","service_id":"slack","capability_id":"message.post","parameters":{}}`

func condition(then, otherwise string) string {
	return `"condition":{"id":"is_bug","left":"a","operator":"equals","right":"b",` +
		`"then":[` + then + `],"else":[` + otherwise + `]}`
}

func TestWorkflowNeedsAReaction(t *testing.T) {
	doc, _ := loadRouter(t)
	schema := doc.Components.Schemas["WorkflowDraft"].Value
	for _, tc := range []struct {
		name  string
		steps string
		valid bool
	}{
		{"reaction without condition", `"reactions":[` + reaction + `]`, true},
		{"reaction in the then branch", `"reactions":[],` + condition(reaction, ""), true},
		{"reaction in the else branch", `"reactions":[],` + condition("", reaction), true},
		{"no reaction and no condition", `"reactions":[]`, false},
		{"two empty branches", `"reactions":[],` + condition("", ""), false},
		{"two empty branches after a reaction", `"reactions":[` + reaction + `],` + condition("", ""), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var value any
			if err := json.Unmarshal([]byte(`{"name":"triage",`+trigger+`,`+tc.steps+`}`), &value); err != nil {
				t.Fatal(err)
			}
			err := schema.VisitJSON(value, openapi3.VisitAsRequest())
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %t, want %t (%v)", err == nil, tc.valid, err)
			}
		})
	}
}

// Some operations promise more than the schema they share with others.
func TestResponsesNarrowTheSharedSchemas(t *testing.T) {
	doc, _ := loadRouter(t)
	created := `{"id":"0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38","name":"triage",` + trigger + `,"reactions":[` + reaction + `],`
	for _, tc := range []struct {
		name      string
		operation string
		status    int
		body      string
		valid     bool
	}{
		{"active subscription", "subscribeToService", http.StatusOK, `{"service_id":"timer","status":"active"}`, true},
		{"subscription to reconnect", "subscribeToService", http.StatusOK, `{"service_id":"timer","status":"reconnect_required"}`, false},
		{"disabled new workflow", "createWorkflow", http.StatusCreated, created + `"enabled":false}`, true},
		{"enabled new workflow", "createWorkflow", http.StatusCreated, created + `"enabled":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkFixture(doc, tc.operation, tc.status, []byte(tc.body))
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %t, want %t (%v)", err == nil, tc.valid, err)
			}
		})
	}
}

func TestNodeJSONPreservesIntegerPrecision(t *testing.T) {
	var node api.Node
	data := []byte(`{"id":"comment","service_id":"github","capability_id":"issue.comment","parameters":{"number":9007199254740993,"decimal":42.0}}`)
	if err := json.Unmarshal(data, &node); err != nil {
		t.Fatal(err)
	}
	if node.Parameters["number"] != json.Number("9007199254740993") || node.Parameters["decimal"] != json.Number("42.0") {
		t.Fatalf("parameters: %#v", node.Parameters)
	}
	if err := json.Unmarshal([]byte(`{"id":"comment","extra":true}`), &node); err == nil {
		t.Fatal("unknown property accepted")
	}
}
