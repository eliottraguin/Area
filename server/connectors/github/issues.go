package github

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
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
	api, err := newClient(ctx, c.Access, r.UserID)
	if err != nil {
		return nil, err
	}
	run, node, ok := strings.Cut(r.IdempotencyKey, ":")
	if !ok || node == "" {
		return nil, &engine.NodeError{Code: engine.CodeInvalidValue, Message: "Missing workflow step identifier", Permanent: true}
	}
	attempts := issueAttempts{pool: c.Access.Pool}
	if err := attempts.reserve(ctx, run, node); err != nil {
		return nil, err
	}
	issue, res, err := api.Issues.Create(ctx, owner, repo, request)
	var failure *engine.NodeError
	if errors.As(err, &failure) && (failure.Code == oauthflow.CodeAccessRenewed || failure.Code == oauthflow.CodeAccessRefreshFailed || failure.Code == oauthflow.CodeAccessUnavailable) {
		if dbErr := attempts.release(ctx, run, node); dbErr != nil {
			return nil, dbErr
		}
		return nil, failure
	}
	if errors.As(err, &failure) && failure.Permanent {
		return nil, failure
	}
	if res == nil {
		return nil, uncertainIssue()
	}
	if res.StatusCode == http.StatusTooManyRequests || (res.StatusCode == http.StatusForbidden &&
		(res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0")) {
		return nil, attempts.rateLimited(ctx, run, node, res.Header)
	}
	if res.StatusCode >= 500 || res.StatusCode == http.StatusRequestTimeout {
		return nil, uncertainIssue()
	}
	if res.StatusCode != http.StatusCreated {
		return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "GitHub rejected issue creation", Permanent: true}
	}
	if err != nil {
		return nil, uncertainIssue()
	}
	return issueOutput(issue)
}

func issueRequest(params map[string]any) (string, string, *ghapi.IssueRequest, error) {
	repo, _ := params["repository"].(string)
	title, _ := params["title"].(string)
	body, _ := params["body"].(string)
	if !repositoryName.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") || strings.TrimSpace(title) == "" {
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
