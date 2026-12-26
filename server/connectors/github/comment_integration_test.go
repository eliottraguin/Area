package github

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

type commentRefresher struct{}

func (commentRefresher) RefreshToken(_ context.Context, tok *oauth2.Token) (*oauth2.Token, error) {
	return tok, nil
}

func TestCommentUncertainAfterSending(t *testing.T) {
	for _, scenario := range []string{"truncated response", "other issue", "cancel after send", "valid response"} {
		t.Run(scenario, func(t *testing.T) {
			_, url := dbtest.New(t)
			pool, err := database.Open(t.Context(), url)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			var auth connections.Authorization
			hash := sha256.Sum256([]byte("comment-test"))
			err = pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('comment@example.test') RETURNING id)
      INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, hash[:]).Scan(&auth.UserID, &auth.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			key := [32]byte{3}
			if err = connections.StoreToken(t.Context(), pool, key, auth, "github", &oauth2.Token{AccessToken: "token", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			var run string
			err = pool.QueryRow(t.Context(), `WITH w AS (INSERT INTO workflows(user_id,name) VALUES($1,'w') RETURNING id),
    e AS (INSERT INTO hook_events(workflow_id,external_id,payload) SELECT id,'event','{}' FROM w RETURNING id,workflow_id)
    INSERT INTO runs(workflow_id,event_id) SELECT workflow_id,id FROM e RETURNING id`, auth.UserID).Scan(&run)
			if err != nil {
				t.Fatal(err)
			}
			c := Reactions{Access: oauthflow.Access{Pool: pool, Key: key, Service: "github", Host: APIHost, Refresher: commentRefresher{}}}
			calls := 0
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			base := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodPost || req.URL.Path != "/repos/org/repo/issues/42/comments" {
					t.Errorf("unexpected request: %s %s", req.Method, req.URL)
				}
				if scenario == "cancel after send" {
					cancel()
					return nil, context.Canceled
				}
				body := `{"html_url":"https://github.com/org/repo/issues/42#issuecomment-8"}`
				if scenario == "truncated response" {
					body = `{"html_url":`
				}
				if scenario == "other issue" {
					body = `{"html_url":"https://github.com/org/repo/issues/43#issuecomment-8"}`
				}
				return &http.Response{StatusCode: http.StatusCreated, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})}
			ctx = context.WithValue(ctx, oauth2.HTTPClient, base)
			reaction := engine.Reaction{UserID: auth.UserID, Capability: "issue.comment", IdempotencyKey: run + ":comment", Parameters: map[string]any{"repository": "org/repo", "number": 42, "body": "hello"}}
			out, err := c.React(ctx, reaction)
			if scenario == "valid response" {
				if err != nil || out["url"] != "https://github.com/org/repo/issues/42#issuecomment-8" {
					t.Fatal(out, err)
				}
				return
			}
			var failure *engine.NodeError
			if !errors.As(err, &failure) || !failure.Permanent || failure.Code != "comment_outcome_unknown" {
				t.Fatalf("unexpected result %v %v", out, err)
			}
			// A retry after cancellation or an ambiguous receipt must not post again.
			retryCtx := context.WithValue(t.Context(), oauth2.HTTPClient, base)
			_, err = c.React(retryCtx, reaction)
			if !errors.As(err, &failure) || failure.Code != "comment_outcome_unknown" || calls != 1 {
				t.Fatalf("retry: calls=%d err=%v", calls, err)
			}
		})
	}
}
