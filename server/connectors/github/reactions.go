package github

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
)

type Reactions struct {
	Access oauthflow.Access
}

var repositoryName = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)

func (c Reactions) React(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	switch r.Capability {
	case "issue.create":
		return c.createIssue(ctx, r)
	default:
		return nil, &engine.NodeError{Code: engine.CodeReactionUnavailable, Message: "Unsupported GitHub reaction", Permanent: true}
	}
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
	tag, err := c.Access.Pool.Exec(ctx, `INSERT INTO github_issue_attempts(run_id,node_key)
		VALUES ($1,$2) ON CONFLICT DO NOTHING`, run, node)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, uncertainIssue()
	}
	issue, res, err := api.Issues.Create(ctx, owner, repo, request)
	var failure *engine.NodeError
	if errors.As(err, &failure) && failure.Permanent {
		return nil, failure
	}
	if res == nil {
		return nil, uncertainIssue()
	}
	if res.StatusCode == http.StatusTooManyRequests || (res.StatusCode == http.StatusForbidden &&
		(res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0")) {
		// GitHub explicitly refused the write. A subsequent attempt is safe.
		if _, err := c.Access.Pool.Exec(ctx, `DELETE FROM github_issue_attempts WHERE run_id=$1 AND node_key=$2`, run, node); err != nil {
			return nil, err
		}
		return nil, &engine.NodeError{Code: engine.CodeReactionFailed, Message: "GitHub rate limit reached"}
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
