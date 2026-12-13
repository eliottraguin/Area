package github

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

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
	var expired bool
	err = c.Access.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM github_rate_limit_windows
		WHERE run_id=$1 AND node_key=$2 AND started_at + interval '1 hour' <= clock_timestamp())`, run, node).Scan(&expired)
	if err != nil {
		return nil, err
	}
	if expired {
		return nil, &engine.NodeError{Code: "rate_limit_timeout", Message: "GitHub rate limit exceeds the one-hour retry window", Permanent: true}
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
	if errors.As(err, &failure) && (failure.Code == "access_renewed" || failure.Code == "access_refresh_failed" || failure.Code == "access_unavailable") {
		if _, dbErr := c.Access.Pool.Exec(ctx, `DELETE FROM github_issue_attempts WHERE run_id=$1 AND node_key=$2`, run, node); dbErr != nil {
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
		return nil, c.rateLimited(ctx, run, node, res.Header)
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

// rateLimited records the first explicit refusal and releases the reservation
// atomically. The one-hour budget survives worker restarts and snoozes.
func (c Reactions) rateLimited(ctx context.Context, run, node string, header http.Header) error {
	delay := time.Minute
	if value := header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
			// A value over one hour cannot fit the retry budget. Cap it
			// before converting to time.Duration to avoid integer overflow.
			if seconds > 3600 {
				delay = time.Hour + time.Second
			} else {
				delay = time.Duration(seconds) * time.Second
			}
		} else if date, err := http.ParseTime(value); err == nil {
			delay = time.Until(date)
		} else {
			return &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	} else if value := header.Get("X-RateLimit-Reset"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
			delay = time.Until(time.Unix(seconds, 0))
		} else {
			return &engine.NodeError{Code: "rate_limit_invalid", Message: "GitHub returned an invalid retry delay", Permanent: true}
		}
	}
	if delay < time.Second {
		delay = time.Second
	}
	tx, err := c.Access.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var started, now time.Time
	err = tx.QueryRow(ctx, `INSERT INTO github_rate_limit_windows (run_id,node_key)
		VALUES ($1,$2) ON CONFLICT (run_id,node_key) DO UPDATE SET node_key=EXCLUDED.node_key
		RETURNING started_at,clock_timestamp()`, run, node).Scan(&started, &now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM github_issue_attempts WHERE run_id=$1 AND node_key=$2`, run, node); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if now.Add(delay).After(started.Add(time.Hour)) {
		return &engine.NodeError{Code: "rate_limit_timeout", Message: "GitHub rate limit exceeds the one-hour retry window", Permanent: true}
	}
	return &engine.NodeError{Code: "rate_limited", Message: "GitHub rate limit reached", RetryAfter: delay}
}
