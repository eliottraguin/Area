package slack

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	slackapi "github.com/slack-go/slack"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors/internal/oauthflow"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

func ownerGrant(t *testing.T) (oauthflow.Access, string, string) {
	t.Helper()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var auth connections.Authorization
	var run string
	hash := sha256.Sum256([]byte("slack-reaction-session"))
	err = pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('sender@example.test') RETURNING id),
		s AS (INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING id,user_id),
		w AS (INSERT INTO workflows(user_id,name) SELECT id,'test' FROM u RETURNING id),
		e AS (INSERT INTO hook_events(workflow_id,external_id,payload) SELECT id,'event','{}' FROM w RETURNING id,workflow_id),
		r AS (INSERT INTO runs(workflow_id,event_id) SELECT workflow_id,id FROM e RETURNING id)
		SELECT s.user_id::text,s.id::text,r.id::text FROM s,r`, hash[:]).Scan(&auth.UserID, &auth.SessionID, &run)
	if err != nil {
		t.Fatal(err)
	}
	key := [32]byte{8}
	token := connections.WithSharedIdentity(&oauth2.Token{AccessToken: "owner-token", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}, connections.SharedIdentity{Tenant: "T1", Subject: "U1"})
	if err := connections.StoreToken(t.Context(), pool, key, auth, "slack", token); err != nil {
		t.Fatal(err)
	}
	return oauthflow.Access{Pool: pool, Key: key, Service: "slack", Host: APIHost, Refresher: testOAuth(t)}, auth.UserID, run
}

func TestReactionUsesOwnersGrant(t *testing.T) {
	access, user, run := ownerGrant(t)
	calls := 0
	refreshCalls := 0
	expectedToken := "owner-token"
	responseBody := `{"ok":true,"channel":"C123","ts":"123.456"}`
	client := &http.Client{Transport: oauthTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/oauth.v2.access" {
			refreshCalls++
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true,"access_token":"renewed","refresh_token":"new-refresh","expires_in":3600}`)), Request: req}, nil
		}
		calls++
		if req.URL.Host != APIHost || req.URL.Path != "/api/chat.postMessage" || req.Header.Get("Authorization") != "Bearer "+expectedToken {
			t.Error("request did not use the owner's Slack access")
		}
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if _, present := req.PostForm["token"]; present || req.PostForm.Get("channel") != "C123" || req.PostForm.Get("text") != "hello" {
			t.Error("invalid request form")
		}
		var blocks slackapi.Blocks
		if err := json.Unmarshal([]byte(req.PostForm.Get("blocks")), &blocks); err != nil || len(blocks.BlockSet) != 1 ||
			!strings.HasPrefix(blocks.BlockSet[0].ID(), notificationPrefix) {
			t.Error("missing notification marker on the delegated write")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(responseBody)), Request: req}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	c := Reactions{Access: access}
	reaction := engine.Reaction{UserID: user, Capability: "message.post", IdempotencyKey: run + ":notify", Parameters: map[string]any{"channel": "C123", "message": "hello"}}
	output, err := c.React(ctx, reaction)
	if err != nil || output["message_id"] != "123.456" || calls != 1 {
		t.Fatalf("post failed: %v, calls=%d", err, calls)
	}
	if _, err := c.React(ctx, reaction); err == nil || calls != 1 {
		t.Fatal("replay made another Slack request")
	}
	responseBody = `{"ok":false,"error":"token_expired"}`
	reaction.IdempotencyKey = run + ":expired"
	_, err = c.React(ctx, reaction)
	var failure *engine.NodeError
	if !errors.As(err, &failure) || failure.Code != oauthflow.CodeAccessRenewed || refreshCalls != 1 {
		t.Fatalf("expired grant was not renewed: %v, refresh calls=%d", err, refreshCalls)
	}
	expectedToken = "renewed"
	responseBody = `{"ok":true,"channel":"C123","ts":"234.567"}`
	output, err = c.React(ctx, reaction)
	if err != nil || output["message_id"] != "234.567" {
		t.Fatalf("retry after renewal failed: %v", err)
	}
	responseBody = `{"ok":false,"error":"token_revoked"}`
	reaction.IdempotencyKey = run + ":revoked"
	_, err = c.React(ctx, reaction)
	if !errors.As(err, &failure) || failure.Code != "reconnect_required" {
		t.Fatalf("revoked grant: %v", err)
	}
	status, err := connections.ListServices(ctx, access.Pool, user)
	if err != nil || len(status) != 1 || !status[0].ReconnectRequired {
		t.Fatalf("revocation was not reflected in the connection: %v", err)
	}
}

func TestRevokedDuringWrite(t *testing.T) {
	access, user, run := ownerGrant(t)
	var writes, refreshes int
	client := &http.Client{Transport: oauthTransport(func(req *http.Request) (*http.Response, error) {
		status, body := http.StatusUnauthorized, "private-data"
		switch req.URL.Path {
		case "/api/chat.postMessage":
			writes++
		case "/api/oauth.v2.access":
			refreshes++
			status, body = http.StatusOK, `{"ok":false,"error":"invalid_refresh_token"}`
		default:
			t.Fatal("unexpected Slack request")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	reaction := engine.Reaction{UserID: user, Capability: "message.post", IdempotencyKey: run + ":notify",
		Parameters: map[string]any{"channel": "C123", "message": "hello"}}
	for range 2 {
		_, err := (Reactions{Access: access}).React(ctx, reaction)
		checkSlackFailure(t, err, "reconnect_required", true)
	}
	if writes != 1 || refreshes != 1 {
		t.Fatalf("expected one refused write and one failed renewal, got %d and %d", writes, refreshes)
	}
}
