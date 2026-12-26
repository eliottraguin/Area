package github

import (
	"context"

	"regexp"
	"strings"
	"unicode/utf8"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
)

var repositoryName = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)

const maxIssueTitleBytes = 256

// GitHub's exact counting rule is undocumented. Use a conservative UTF-8
// byte limit and never cut in the middle of a character.
func issueTitle(title string) string {
	if len(title) <= maxIssueTitleBytes {
		return title
	}
	const ellipsis = "…"
	end := maxIssueTitleBytes - len(ellipsis)
	for !utf8.RuneStart(title[end]) {
		end--
	}
	return title[:end] + ellipsis
}

func (c Reactions) createIssue(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	owner, repo, request, err := issueRequest(r.Parameters)
	if err != nil {
		return nil, err
	}
	body, err := (issueTrace{c.Access.Key}).outbound(r.TriggerTrace, owner+"/"+repo, request.GetBody())
	if err != nil {
		return nil, err
	}
	request.Body = &body
	return write(ctx, c, r, uncertainIssue, func(api *ghapi.Client) (*ghapi.Issue, *ghapi.Response, error) {
		return api.Issues.Create(ctx, owner, repo, request)
	}, issueOutput)
}

func validRepository(repo string) bool {
	return repositoryName.MatchString(repo) && !strings.HasSuffix(repo, "/.") && !strings.HasSuffix(repo, "/..")
}

func issueRequest(params map[string]any) (string, string, *ghapi.IssueRequest, error) {
	repo, _ := params["repository"].(string)
	title, _ := params["title"].(string)
	body, _ := params["body"].(string)
	if !validRepository(repo) || strings.TrimSpace(title) == "" {
		return "", "", nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Expected owner/repository and a non-empty issue title", Permanent: true}
	}
	title = issueTitle(title)
	text := []rune(body)
	if len(text) > 500 {
		body = string(text[:499]) + "…"
	}
	owner, name, _ := strings.Cut(repo, "/")
	return owner, name, &ghapi.IssueRequest{Title: &title, Body: &body}, nil
}

func issueOutput(issue *ghapi.Issue) (map[string]any, error) {
	if issue == nil || issue.GetNumber() <= 0 || issue.GetTitle() == "" || !strings.HasPrefix(issue.GetHTMLURL(), "https://github.com/") {
		return nil, uncertainIssue()
	}
	return map[string]any{"number": issue.GetNumber(), "title": issue.GetTitle(), "url": issue.GetHTMLURL()}, nil
}

func uncertainIssue() error {
	return &engine.NodeError{Code: "issue_outcome_unknown", Message: "Check the repository before repeating this issue creation", Permanent: true}
}
