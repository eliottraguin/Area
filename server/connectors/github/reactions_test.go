package github

import (
	"errors"
	"strings"
	"testing"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestIssueRequest(t *testing.T) {
	for _, repo := range []string{"", "org", "org/..", "org/repo?x", "org/repo/issues", "https://example.test/other"} {
		if _, _, _, err := issueRequest(map[string]any{"repository": repo, "title": "Test"}); err == nil {
			t.Errorf("accepted invalid repository %q", repo)
		}
	}
	params := map[string]any{"repository": "team/area-test", "title": "Subject", "body": strings.Repeat("é", 501)}
	_, _, req, err := issueRequest(params)
	if err != nil {
		t.Fatal(err)
	}
	if req.Body == nil || *req.Body != strings.Repeat("é", 499)+"…" {
		t.Fatal("expected a bounded UTF-8 excerpt")
	}
}

func TestIssueReceiptRequiresWebURL(t *testing.T) {
	for _, issue := range []*ghapi.Issue{nil, {}, {Number: new(1), Title: new("Bug"), HTMLURL: new("https://other.example/")}} {
		var failure *engine.NodeError
		output, err := issueOutput(issue)
		if output != nil || !errors.As(err, &failure) || !failure.Permanent || failure.Code != "issue_outcome_unknown" {
			t.Fatal("an incomplete receipt must stop the run")
		}
	}
}
