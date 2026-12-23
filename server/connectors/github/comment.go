package github

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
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
	}, commentOutput)
}

// The engine preserves integer template values as json.Number.
func issueNumber(value any) int {
	switch n := value.(type) {
	case int:
		return n
	case json.Number:
		number, err := strconv.Atoi(n.String())
		if err == nil {
			return number
		}
	}
	return 0
}

func commentOutput(comment *ghapi.IssueComment) (map[string]any, error) {
	if comment == nil || !strings.HasPrefix(comment.GetHTMLURL(), "https://github.com/") || !strings.Contains(comment.GetHTMLURL(), "#issuecomment-") {
		return nil, uncertainComment()
	}
	return map[string]any{"url": comment.GetHTMLURL()}, nil
}

func uncertainComment() error {
	return permanent("comment_outcome_unknown", "Check the GitHub issue before repeating this comment")
}
