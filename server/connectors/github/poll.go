package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

type issueSource struct{ access oauthflow.Access }

// Keep the lower bound fixed across pages. Start the next scan just before
// this one began so arrivals during pagination are replayed by stable ID.
type issueCursor struct {
	From    time.Time `json:"from"`
	Started time.Time `json:"started,omitzero"`
	Page    int       `json:"page,omitempty"`
}

func (s issueSource) poll(ctx context.Context, req hooks.PollRequest) (hooks.Page, error) {
	repo, _ := req.Parameters["repository"].(string)
	if !validRepository(repo) {
		return hooks.Page{}, permanent(engine.CodeInvalidValue, "Expected a GitHub repository as owner/name")
	}
	api, err := newClient(ctx, s.access, req.Owner)
	if err != nil {
		return hooks.Page{}, err
	}
	return (issueTrace{s.access.Key}).scan(ctx, api, repo, req)
}

func invalidPage() error {
	return &engine.NodeError{Code: "invalid_issue_page", Message: "Could not read the GitHub issue list"}
}

func readIssueCursor(req hooks.PollRequest) (issueCursor, error) {
	var pos issueCursor
	if req.Cursor != "" {
		if json.Unmarshal([]byte(req.Cursor), &pos) != nil || pos.From.IsZero() || pos.Page < 0 || (pos.Page > 0) == pos.Started.IsZero() {
			return issueCursor{}, invalidPage()
		}
	}
	if pos.From.Before(req.Since) {
		pos.From = req.Since
	}
	if pos.Page == 0 {
		pos.Started = time.Now().UTC()
		pos.Page = 1
	}
	return pos, nil
}

func (t issueTrace) scan(ctx context.Context, api *ghapi.Client, repo string, req hooks.PollRequest) (hooks.Page, error) {
	pos, err := readIssueCursor(req)
	if err != nil {
		return hooks.Page{}, err
	}
	owner, name, _ := strings.Cut(repo, "/")
	// GitHub filters by update time and includes PRs, even for state=all.
	// Check creation time separately to exclude edits and reopenings.
	issues, res, err := api.Issues.ListByRepo(ctx, owner, name, &ghapi.IssueListByRepoOptions{
		State: "all", Sort: "created", Direction: "desc", Since: pos.From.Add(-time.Second),
		ListOptions: ghapi.ListOptions{Page: pos.Page, PerPage: 100},
	})
	if err != nil {
		return hooks.Page{}, pollError(res, err)
	}
	if issues == nil || res.StatusCode != http.StatusOK || res.NextPage != 0 && res.NextPage != pos.Page+1 {
		return hooks.Page{}, invalidPage()
	}
	page := hooks.Page{More: res.NextPage != 0}
	page.Occurrences, err = t.occurrences(repo, pos.From, issues)
	if err != nil {
		return hooks.Page{}, err
	}
	pos.Page = res.NextPage
	if !page.More {
		pos.From = pos.Started.Add(-time.Minute)
		if pos.From.Before(req.Since) {
			pos.From = req.Since
		}
		pos.Started = time.Time{}
	}
	next, err := json.Marshal(pos)
	if err != nil {
		return hooks.Page{}, invalidPage()
	}
	page.Next = string(next)
	return page, nil
}

func pollError(res *ghapi.Response, err error) error {
	var failure *engine.NodeError
	if errors.As(err, &failure) {
		return failure
	}
	if res != nil {
		if limited(res) {
			delay, err := retryDelay(res.Header)
			if err != nil {
				return err
			}
			return &engine.NodeError{Code: "rate_limited", Message: "GitHub rate limit reached", RetryAfter: delay}
		}
		if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestTimeout {
			return refusal(res.StatusCode)
		}
	}
	return &engine.NodeError{Code: "github_unavailable", Message: "Could not read GitHub issues. AREA will retry"}
}

func (t issueTrace) occurrences(repo string, from time.Time, issues []*ghapi.Issue) ([]hooks.Occurrence, error) {
	var events []hooks.Occurrence
	for _, issue := range issues {
		if issue == nil {
			return nil, invalidPage()
		}
		if issue.IsPullRequest() {
			continue
		}
		created := issue.GetCreatedAt().Time
		if created.IsZero() {
			return nil, invalidPage()
		}
		if created.Before(from) {
			continue
		}
		if issue.GetID() <= 0 {
			return nil, invalidPage()
		}
		output, err := issueOutput(issue)
		if err != nil {
			return nil, invalidPage()
		}
		body, path, ok := t.inbound(repo, issue.GetBody())
		if !ok {
			continue
		}
		output["repository"], output["body"], output[engine.TriggerTraceKey] = repo, body, path
		payload, err := json.Marshal(output)
		if err != nil {
			return nil, invalidPage()
		}
		events = append(events, hooks.Occurrence{ExternalID: "github:issue:" + strconv.FormatInt(issue.GetID(), 10), OccurredAt: created, Payload: payload})
	}
	return events, nil
}
