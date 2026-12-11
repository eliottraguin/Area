package engine

import (
	"strings"
	"testing"
)

func TestEvaluate(t *testing.T) {
	for _, tc := range []struct {
		operator, left, right string
		want                  bool
	}{
		{"equals", "bug", "bug", true},
		{"equals", "Bug", "bug", false},
		{"not_equals", "Bug", "bug", true},
		{"contains", "debug logs", "bug", true},
		{"contains", "Bug", "bug", false},
		{"contains_word", "Bug on the sign-in page", "bug", true},
		{"contains_word", "we found a BUG.", "bug", true},
		{"contains_word", "debug logs", "bug", false},
		{"contains_word", "bugs everywhere", "bug", false},
		{"contains_word", "bug_report", "bug", false},
		{"contains_word", "débug", "bug", false},
		{"contains_word", "anything", "", false},
		{"contains_word", "version 1x5", "1.5", false},
		{"greater_than", "10", "9", true},
		{"greater_than", "9", "10", false},
		{"less_than", " 2.5 ", "3", true},
		{"greater_than", "9007199254740993", "9007199254740992", true},
		{"less_than", "1", "1." + strings.Repeat("0", 60) + "1", true},
		{"greater_than", "010", "9", true},
		{"less_than", "1e3", "1001", true},
	} {
		got, err := evaluate(tc.operator, tc.left, tc.right)
		if err != nil || got != tc.want {
			t.Errorf("%q %s %q = %v, %v; want %v", tc.left, tc.operator, tc.right, got, err, tc.want)
		}
	}
}

func TestEvaluateRefuses(t *testing.T) {
	for _, tc := range []struct{ operator, left, right string }{
		{"greater_than", "ten", "9"},
		{"less_than", "1", ""},
		{"greater_than", "Inf", "1"},
		{"less_than", "1/3", "1"},
		{"matches", "a", "a"},
	} {
		if _, err := evaluate(tc.operator, tc.left, tc.right); err == nil || err.Code != CodeInvalidValue || !err.Permanent {
			t.Errorf("%q %s %q: error = %v, want a permanent %s", tc.left, tc.operator, tc.right, err, CodeInvalidValue)
		}
	}
}
