package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	ghapi "github.com/google/go-github/v82/github"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

func TestIssuePages(t *testing.T) {
	var since string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/repos/a/b/issues" || q.Get("state") != "all" || q.Get("sort") != "created" || q.Get("direction") != "desc" || q.Get("since") == "" {
			t.Error(r.URL)
		}
		switch q.Get("page") {
		case "1":
			since = q.Get("since")
			w.Header().Set("Link", `<https://api.github.com/repos/a/b/issues?page=2>; rel="next", <https://api.github.com/repos/a/b/issues?page=2>; rel="last"`)
			_, _ = w.Write([]byte(`[{"pull_request":{}},{"id":1,"number":42,"created_at":"2026-01-02T00:00:00Z","state":"closed","title":"Test","html_url":"https://github.com/a/b/issues/42"}]`))
		case "2":
			w.Header().Set("Link", `<https://api.github.com/repos/a/b/issues?page=1>; rel="prev"`)
			if since != q.Get("since") {
				t.Error("changed scan boundary")
			}
			_, _ = w.Write([]byte(`[{"created_at":"2025-01-01T00:00:00Z","state":"open"}]`))
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	api := ghapi.NewClient(server.Client())
	api.BaseURL, _ = url.Parse(server.URL + "/")
	trace := issueTrace{}
	req := hooks.PollRequest{Since: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	page, err := trace.scan(t.Context(), api, "a/b", req)
	if err != nil || !page.More || len(page.Occurrences) != 1 || page.Occurrences[0].ExternalID != "github:issue:1" {
		t.Fatal(page, err)
	}
	req.Cursor = page.Next
	page, err = trace.scan(t.Context(), api, "a/b", req)
	if err != nil || page.More || len(page.Occurrences) != 0 || page.Next == req.Cursor {
		t.Fatal(page, err)
	}
}

func TestInvalidIssuePages(t *testing.T) {
	for _, raw := range []string{"{", "null", "{}", `{"page":2,"from":"2026-01-01T00:00:00Z"}`, `{"page":-1,"from":"2026-01-01T00:00:00Z"}`} {
		if _, err := readIssueCursor(hooks.PollRequest{Cursor: raw}); err == nil {
			t.Error(raw)
		}
	}
	for _, issue := range []*ghapi.Issue{nil, {}, {CreatedAt: &ghapi.Timestamp{Time: time.Now()}}, {ID: new(int64(1)), CreatedAt: &ghapi.Timestamp{Time: time.Now()}}} {
		if _, err := (issueTrace{}).occurrences("a/b", time.Time{}, []*ghapi.Issue{issue}); err == nil {
			t.Error(issue)
		}
	}
	if _, err := (issueSource{}).poll(t.Context(), hooks.PollRequest{}); err == nil {
		t.Error("invalid repository")
	}
}
func TestIssueReadErrors(t *testing.T) {
	for status, code := range map[int]string{403: "insufficient_permissions", 404: "repository_unavailable", 408: "github_unavailable", 429: "rate_limited", 503: "github_unavailable"} {
		err := pollError(&ghapi.Response{Response: &http.Response{StatusCode: status}}, errors.New("private"))
		var f *engine.NodeError
		if !errors.As(err, &f) || f.Code != code || status == 429 && f.RetryAfter != time.Minute {
			t.Fatal(status, err)
		}
	}
	rejected := permanent("reconnect_required", "Reconnect")
	if !errors.Is(pollError(nil, rejected), rejected) {
		t.Error("lost grant failure")
	}
}

func TestIssuePollSecondaryLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "100")
		w.Header().Set("X-RateLimit-Reset", "2000000000")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"documentation_url":"https://docs.github.com/rest/using-the-rest-api/rate-limits-for-the-rest-api#about-secondary-rate-limits"}`))
	}))
	defer server.Close()
	api := ghapi.NewClient(server.Client())
	api.BaseURL, _ = url.Parse(server.URL + "/")
	page, err := (issueTrace{}).scan(t.Context(), api, "a/b", hooks.PollRequest{Since: time.Now().UTC()})
	var f *engine.NodeError
	if !errors.As(err, &f) || f.Code != "rate_limited" || f.Permanent || f.RetryAfter != time.Minute || page.Next != "" {
		t.Fatalf("expected a retry without cursor movement, got %v, %v", page, err)
	}
}

func TestIssuePaginationRejectsAmbiguousNext(t *testing.T) {
	const next = `<https://api.github.com/repos/a/b/issues?page=2>; rel="next"`
	const last = `<https://api.github.com/repos/a/b/issues?page=3>; rel="last"`
	for name, links := range map[string][]string{
		"token":                        {`<https://api.github.com/repos/a/b/issues?page=bad>; rel="next"`},
		"cursor":                       {`<https://api.github.com/repos/a/b/issues?cursor=token>; rel="next"`},
		"after":                        {`<https://api.github.com/repos/a/b/issues?after=abc>; rel="next"`},
		"missing page":                 {`<https://api.github.com/repos/a/b/issues>; rel="next"`},
		"bad URL":                      {`<%zz>; rel="next"`},
		"missing brackets":             {`broken; rel="next"`},
		"zero":                         {`<https://api.github.com/repos/a/b/issues?page=0>; rel="next"`},
		"skip":                         {`<https://api.github.com/repos/a/b/issues?page=3>; rel="next"`},
		"duplicate page":               {`<https://api.github.com/repos/a/b/issues?page=2&page=3>; rel="next"`},
		"duplicate next":               {next + ", " + next},
		"second header ignored by SDK": {last, next},
		"mixed":                        {`<https://api.github.com/repos/a/b/issues?page=2&after=abc>; rel="next"`},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for _, link := range links {
					w.Header().Add("Link", link)
				}
				_, _ = w.Write([]byte(`[{"id":1,"number":1,"created_at":"2026-01-02T00:00:00Z","title":"Test","html_url":"https://github.com/a/b/issues/1"}]`))
			}))
			defer server.Close()
			api := ghapi.NewClient(server.Client())
			api.BaseURL, _ = url.Parse(server.URL + "/")
			req := hooks.PollRequest{Cursor: `{"from":"2026-01-01T00:00:00Z"}`}
			page, err := (issueTrace{}).scan(t.Context(), api, "a/b", req)
			var f *engine.NodeError
			if !errors.As(err, &f) || f.Code != "invalid_issue_page" || f.Permanent || page.More || page.Next != "" || len(page.Occurrences) != 0 {
				t.Fatalf("bad pagination produced cursor %q, %d events, error %v", page.Next, len(page.Occurrences), err)
			}
		})
	}
}

// An offset is not a snapshot. Deleting #102 moves #2 onto the already
// committed page. Only recent issues can be recovered by the next scan.
func TestIssueOffsetDeletion(t *testing.T) {
	const created = "2026-01-02T00:00:00Z"
	var issues []map[string]any
	for i := 102; i >= 1; i-- {
		issues = append(issues, map[string]any{"id": i, "number": i, "title": "Test", "created_at": created, "html_url": fmt.Sprintf("https://github.com/a/b/issues/%d", i)})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const size = 100
		var results []map[string]any
		switch r.URL.Query().Get("page") {
		case "1":
			w.Header().Set("Link", `<https://api.github.com/repos/a/b/issues?page=2>; rel="next"`)
			results = issues[:size]
		case "2":
			remaining := issues[1:] // #102 was removed after the first page.
			results = remaining[size:]
		default:
			t.Error(r.URL)
		}
		if err := json.NewEncoder(w).Encode(results); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	api := ghapi.NewClient(server.Client())
	api.BaseURL, _ = url.Parse(server.URL + "/")
	req := hooks.PollRequest{Cursor: `{"from":"2026-01-01T00:00:00Z","started":"2026-01-02T01:00:00Z","page":1}`}
	seen := map[string]bool{}
	for _, more := range []bool{true, false} {
		page, err := (issueTrace{}).scan(t.Context(), api, "a/b", req)
		if err != nil || page.More != more {
			t.Fatal(page.More, err)
		}
		for _, event := range page.Occurrences {
			seen[event.ExternalID] = true
		}
		req.Cursor = page.Next
	}
	var next issueCursor
	if err := json.Unmarshal([]byte(req.Cursor), &next); err != nil || next.From.Format(time.RFC3339) != "2026-01-02T00:59:00Z" {
		t.Fatal(req.Cursor, err)
	}
	if len(seen) != 101 || seen["github:issue:2"] || !seen["github:issue:1"] {
		t.Fatal("unexpected offset behavior", seen)
	}
}
