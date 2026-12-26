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
		{"org/..", 42, "x"}, {"org/r", 42, " "}, {"org/r", 42, "\u00a0\u2003\n"}, {"org/r", 0, "x"}, {"org/r", -1, "x"}, {"org/r", "42", "x"}, {"org/r", nil, "x"}, {"org/r", json.Number("1.2"), "x"}, {"org/r", json.Number("999999999999999999999"), "x"},
	} {
		_, err := (Reactions{}).React(t.Context(), engine.Reaction{Capability: "issue.comment", Parameters: map[string]any{"repository": tc.repo, "number": tc.n, "body": tc.body}})
		var failure *engine.NodeError
		if !errors.As(err, &failure) || failure.Code != engine.CodeInvalidValue || !failure.Permanent {
			t.Error(tc, err)
		}
	}
	for _, n := range []any{json.Number("42"), json.Number("42.0"), json.Number("4.2e1"), 42, 42.0} {
		if issueNumber(n) != 42 {
			t.Errorf("valid number rejected: %v", n)
		}
	}
}

func TestCommentOutput(t *testing.T) {
	for _, url := range []string{
		"", "https://example.test/a/b/issues/1#issuecomment-8", "https://github.com/#issuecomment-", "https://github.com/a/b/issues/1#issuecomment-abc",
		"https://github.com/a/b/issues/1#issuecomment-0", "https://github.com/a/b/issues/1#issuecomment-08", "https://github.com/a/b/issues/2#issuecomment-8",
		"https://github.com/a/other/issues/1#issuecomment-8", "https://github.com/a/b/issues/1/extra#issuecomment-8", "https://github.com/a/b/issues/1?x=1#issuecomment-8",
		"https://user@github.com/a/b/issues/1#issuecomment-8", "https://github.com:443/a/b/issues/1#issuecomment-8", "https://github.com/a/b/issues/1#issuecomment-8extra",
	} {
		_, err := commentOutput(&ghapi.IssueComment{HTMLURL: &url}, "a", "b", 1)
		var failure *engine.NodeError
		if !errors.As(err, &failure) || !failure.Permanent || failure.Code != "comment_outcome_unknown" {
			t.Errorf("%q: %v", url, err)
		}
	}
	if _, err := commentOutput(nil, "a", "b", 1); err == nil {
		t.Fatal("nil response accepted")
	}
	for _, url := range []string{"https://github.com/a/b/issues/1#issuecomment-8", "https://github.com/A/B/pull/1#issuecomment-8"} {
		out, err := commentOutput(&ghapi.IssueComment{HTMLURL: &url}, "a", "b", 1)
		if err != nil || len(out) != 1 || out["url"] != url {
			t.Fatal(out, err)
		}
	}
}
