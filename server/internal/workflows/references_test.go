package workflows_test

import (
	"testing"

	"github.com/eliottraguin/area/server/internal/workflows"
)

func TestExpand(t *testing.T) {
	values := map[string]string{
		"mail.subject": "Bug on the sign-in page",
		"mail.body":    "{{ mail.subject }}",
		"issue.url":    "",
	}
	lookup := func(node, key string) (string, bool) {
		v, ok := values[node+"."+key]
		return v, ok
	}
	for name, tc := range map[string]struct{ text, want, missing string }{
		"no reference":                  {text: "plain text", want: "plain text"},
		"one reference":                 {text: "{{ mail.subject }}", want: "Bug on the sign-in page"},
		"inside a text":                 {text: "New: {{mail.subject}}!", want: "New: Bug on the sign-in page!"},
		"a value is not expanded again": {text: "{{ mail.body }}", want: "{{ mail.subject }}"},
		"an empty value is a value":     {text: "<{{ issue.url }}>", want: "<>"},
		"a missing value":               {text: "{{ mail.subject }} {{ issue.number }}", missing: "{{ issue.number }}"},
		"the first missing one":         {text: "{{ a.x }} {{ b.y }}", missing: "{{ a.x }}"},
		"a malformed reference":         {text: "{{ mail }}", missing: "{{ mail }}"},
	} {
		t.Run(name, func(t *testing.T) {
			got, missing := workflows.Expand(tc.text, lookup)
			if got != tc.want || missing != tc.missing {
				t.Fatalf("Expand(%q) = %q, %q; want %q, %q", tc.text, got, missing, tc.want, tc.missing)
			}
		})
	}
}

func TestReference(t *testing.T) {
	if node, key, ok := workflows.Reference("{{ issue.number }}"); !ok || node != "issue" || key != "number" {
		t.Fatalf("Reference = %q, %q, %v", node, key, ok)
	}
	for _, text := range []string{"", "issue.number", " {{ issue.number }}", "{{ a.b }}{{ c.d }}", "{{ issue }}"} {
		if _, _, ok := workflows.Reference(text); ok {
			t.Errorf("Reference(%q) accepted", text)
		}
	}
}
