package github

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/numeric"
)

func (c Reactions) comment(ctx context.Context, r engine.Reaction) (map[string]any, error) {
	repository, _ := r.Parameters["repository"].(string)
	body, _ := r.Parameters["body"].(string)
	number := issueNumber(r.Parameters["number"])
	if !validRepository(repository) || number <= 0 || strings.TrimSpace(body) == "" {
		return nil, permanent(engine.CodeInvalidValue, "Expected owner/repository, a positive issue number and a non-empty comment")
	}
	owner, repo, _ := strings.Cut(repository, "/")
	return write(ctx, c, r, uncertainComment, func(api *ghapi.Client) (*ghapi.IssueComment, *ghapi.Response, error) {
		return api.Issues.CreateComment(ctx, owner, repo, number, &ghapi.IssueComment{Body: &body})
	}, func(comment *ghapi.IssueComment) (map[string]any, error) {
		return commentOutput(comment, owner, repo, number)
	})
}

func issueNumber(value any) int {
	n, _ := numeric.Integer(value)
	return n
}

var commentFragment = regexp.MustCompile(`^issuecomment-[1-9][0-9]*$`)

func commentOutput(comment *ghapi.IssueComment, owner, repo string, number int) (map[string]any, error) {
	if comment == nil {
		return nil, uncertainComment()
	}
	u, err := url.Parse(comment.GetHTMLURL())
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.RawPath != "" || u.RawFragment != "" || !commentFragment.MatchString(u.Fragment) {
		return nil, uncertainComment()
	}
	parts := strings.Split(u.Path, "/")
	if len(parts) != 5 || parts[0] != "" || !strings.EqualFold(parts[1], owner) || !strings.EqualFold(parts[2], repo) ||
		(parts[3] != "issues" && parts[3] != "pull") || parts[4] != strconv.Itoa(number) {
		return nil, uncertainComment()
	}
	return map[string]any{"url": comment.GetHTMLURL()}, nil
}

func uncertainComment() error {
	return permanent("comment_outcome_unknown", "Check the GitHub issue before repeating this comment")
}
