package github

import (
	"encoding/json"
	"errors"
	"testing"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestCommentParameters(t *testing.T) {
	for _, tc := range []struct {
		repo string
		n    any
		body string
	}{
		{"org/..", 42, "x"}, {"org/r", 42, " "}, {"org/r", 0, "x"}, {"org/r", -1, "x"}, {"org/r", "42", "x"}, {"org/r", nil, "x"}, {"org/r", json.Number("1.2"), "x"}, {"org/r", json.Number("999999999999999999999"), "x"},
	} {
		_, err := (Reactions{}).React(t.Context(), engine.Reaction{Capability: "issue.comment", Parameters: map[string]any{"repository": tc.repo, "number": tc.n, "body": tc.body}})
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != engine.CodeInvalidValue || !failure.Permanent {
			t.Error(tc, err)
		}
	}
	if issueNumber(json.Number("42")) != 42 || issueNumber(42) != 42 {
		t.Fatal("valid number rejected")
	}
}
func TestCommentOutput(t *testing.T) {
	for _, comment := range []*ghapi.IssueComment{nil, {}, {HTMLURL: new("https://example.test/#issuecomment-8")}, {HTMLURL: new("https://github.com/a/b/issues/1")}} {
		_, err := commentOutput(comment)
		var failure *engine.NodeError
		if !errors.As(err, &failure) || !failure.Permanent || failure.Code != "comment_outcome_unknown" {
			t.Fatal(err)
		}
	}
	url := "https://github.com/a/b/issues/1#issuecomment-8"
	out, err := commentOutput(&ghapi.IssueComment{HTMLURL: &url})
	if err != nil || len(out) != 1 || out["url"] != url {
		t.Fatal(out, err)
	}
}
