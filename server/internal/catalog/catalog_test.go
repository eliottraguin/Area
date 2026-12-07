package catalog_test

import (
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/internal/catalog"
)

func valid() catalog.Service {
	return catalog.Service{
		ID: "tracker", Name: "Tracker", Description: "Issues",
		Actions: []catalog.Capability{{
			ID: "issue.opened", Description: "An issue was opened",
			Parameters: []catalog.Parameter{{Name: "project", Type: catalog.String, Required: true}},
			Outputs:    map[string]catalog.ValueType{"number": catalog.Integer},
		}},
		Reactions: []catalog.Capability{{ID: "issue.close", Description: "Close an issue"}},
	}
}

func TestNewRejectsInvalidDescriptors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*catalog.Service)
		want   string
	}{
		{"empty service id", func(s *catalog.Service) { s.ID = "" }, "identifier must match"},
		{"translated service id", func(s *catalog.Service) { s.ID = "Suivi des tickets" }, "identifier must match"},
		{"no name", func(s *catalog.Service) { s.Name = " " }, "name and a description"},
		{"no description", func(s *catalog.Service) { s.Description = "" }, "name and a description"},
		{"no capability", func(s *catalog.Service) { s.Actions, s.Reactions = nil, nil }, "no Action nor REAction"},
		{"bad capability id", func(s *catalog.Service) { s.Actions[0].ID = "issue..opened" }, "identifier must match"},
		{"duplicate action id", func(s *catalog.Service) { s.Actions = append(s.Actions, s.Actions[0]) }, `"issue.opened" is declared twice`},
		{"id shared by an action and a reaction", func(s *catalog.Service) { s.Reactions[0].ID = "issue.opened" }, `"issue.opened" is declared twice`},
		{"capability without description", func(s *catalog.Service) { s.Reactions[0].Description = "" }, "description is required"},
		{"bad parameter name", func(s *catalog.Service) { s.Actions[0].Parameters[0].Name = "Project" }, `parameter "Project" must match`},
		{"duplicate parameter", func(s *catalog.Service) {
			s.Actions[0].Parameters = append(s.Actions[0].Parameters, s.Actions[0].Parameters[0])
		}, `parameter "project" is declared twice`},
		{"unknown parameter type", func(s *catalog.Service) { s.Actions[0].Parameters[0].Type = "date" }, `unknown type "date"`},
		{"unreferenceable output", func(s *catalog.Service) { s.Actions[0].Outputs["html.url"] = catalog.String }, `output "html.url" must match`},
		{"unknown output type", func(s *catalog.Service) { s.Actions[0].Outputs["number"] = "" }, `unknown type ""`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := valid()
			tc.mutate(&service)
			_, err := catalog.New(service)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestNewRejectsDuplicateServiceIDs(t *testing.T) {
	_, err := catalog.New(valid(), valid())
	if err == nil || !strings.Contains(err.Error(), `"tracker" is registered twice`) {
		t.Fatalf("error = %v, want a duplicate service", err)
	}
}

func TestRegisteredDescriptorsCannotBeChanged(t *testing.T) {
	service := valid()
	registry, err := catalog.New(service)
	if err != nil {
		t.Fatal(err)
	}
	service.Actions[0].ID = "changed"
	registry.Services()[0].Actions[0].Outputs["number"] = catalog.String

	got := registry.Services()[0].Actions[0]
	if got.ID != "issue.opened" || got.Outputs["number"] != catalog.Integer {
		t.Fatalf("the registry was changed from outside: %+v", got)
	}
}
