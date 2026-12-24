package gmail

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

func deliveryFixture(t *testing.T) (engine.Connector, engine.Reaction) {
	t.Helper()
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var auth connections.Authorization
	var run string
	hash := sha256.Sum256([]byte("gmail-reaction-session"))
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
	token := &oauth2.Token{AccessToken: "owner-token", RefreshToken: "refresh", Expiry: time.Now().Add(time.Hour)}
	if err := connections.StoreToken(t.Context(), pool, key, auth, "gmail", token); err != nil {
		t.Fatal(err)
	}
	c := Register().Workflow(pool, key, testProvider(t)).Reaction
	r := engine.Reaction{UserID: auth.UserID, Capability: "mail.send", IdempotencyKey: run + ":notify", Parameters: map[string]any{"to": "a@example.org", "subject": "Hello", "body": "Hi"}}
	return c, r
}

func TestReactionUsesOwnersGrant(t *testing.T) {
	c, r := deliveryFixture(t)
	calls := 0
	status := http.StatusTooManyRequests
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.Host != APIHost || req.URL.Path != "/gmail/v1/users/me/messages/send" || req.Header.Get("Authorization") != "Bearer owner-token" {
			t.Fatal("unexpected send request")
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`)), Request: req}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	var failure *engine.NodeError
	if _, err := c.React(ctx, r); !errors.As(err, &failure) || failure.RetryAfter <= 0 {
		t.Fatalf("expected retry: %v", err)
	}
	status = http.StatusOK
	if out, err := c.React(ctx, r); err != nil || out["message_id"] != "sent" {
		t.Fatalf("send: %v %v", out, err)
	}
	if _, err := c.React(ctx, r); err == nil || calls != 2 {
		t.Fatal("duplicate send")
	}
	status = http.StatusServiceUnavailable
	r.IdempotencyKey += "-unknown"
	for range 2 {
		if _, err := c.React(ctx, r); !errors.As(err, &failure) || failure.Code != "message_outcome_unknown" || !failure.Permanent {
			t.Fatalf("unknown result: %v", err)
		}
	}
	if calls != 3 {
		t.Fatal("retried uncertain send")
	}
}

func TestConcurrentGmailDelivery(t *testing.T) {
	c, r := deliveryFixture(t)
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`))}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := c.React(ctx, r)
			results <- err
		}()
	}
	var succeeded int
	for range 2 {
		err := <-results
		var failure *engine.NodeError
		if err == nil {
			succeeded++
		} else if !errors.As(err, &failure) || failure.Code != "message_outcome_unknown" || !failure.Permanent {
			t.Errorf("unexpected duplicate error: %v", err)
		}
	}
	if calls.Load() != 1 || succeeded != 1 {
		t.Fatalf("concurrent delivery: requests=%d success=%d", calls.Load(), succeeded)
	}
}

func TestGmailSendRefusals(t *testing.T) {
	c, r := deliveryFixture(t)
	var calls int
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{"Retry-After": {"12"}},
				Body: io.NopCloser(strings.NewReader(`{"error":{"code":403,"errors":[{"reason":"userRateLimitExceeded"}]}}`))}, nil
		case 2:
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		case 3:
			if req.URL.Host != "oauth2.googleapis.com" || req.URL.Path != "/token" {
				t.Fatal("expected grant renewal")
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"access_token":"renewed","expires_in":3600}`))}, nil
		default:
			if req.Header.Get("Authorization") != "Bearer renewed" {
				t.Fatal("repeated rejected grant")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`))}, nil
		}
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	var failure *engine.NodeError
	if _, err := c.React(ctx, r); !errors.As(err, &failure) || failure.Code != "rate_limited" || failure.RetryAfter != 12*time.Second || failure.Permanent {
		t.Fatalf("expected a bounded retry for 403: %v", err)
	}
	if _, err := c.React(ctx, r); !errors.As(err, &failure) || failure.Code != "access_renewed" || failure.Permanent {
		t.Fatalf("expected a safe retry on renewal: %v", err)
	}
	if out, err := c.React(ctx, r); err != nil || out["message_id"] != "sent" || calls != 4 {
		t.Fatalf("send after refusal: calls=%d err=%v", calls, err)
	}
}
