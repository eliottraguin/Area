package slack

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

func TestMessageAttempts(t *testing.T) {
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var run string
	err = pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('slack@example.test') RETURNING id),
		w AS (INSERT INTO workflows(user_id,name) SELECT id,'test' FROM u RETURNING id),
		e AS (INSERT INTO hook_events(workflow_id,external_id,payload) SELECT id,'event','{}' FROM w RETURNING id,workflow_id)
		INSERT INTO runs(workflow_id,event_id) SELECT workflow_id,id FROM e RETURNING id`).Scan(&run)
	if err != nil {
		t.Fatal(err)
	}
	a := messageAttempts{pool: pool}
	if err := a.reserve(t.Context(), run, "send"); err != nil {
		t.Fatal(err)
	}
	var failure *engine.NodeError
	if err := a.reserve(t.Context(), run, "send"); !errors.As(err, &failure) || failure.Code != "message_outcome_unknown" || !failure.Permanent {
		t.Fatalf("duplicate reserve: %v", err)
	}
	// The job can be cancelled during token renewal after Slack refused the post.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.release(ctx, run, "send"); err != nil {
		t.Fatalf("release after cancellation: %v", err)
	}
	if err := a.reserve(t.Context(), run, "send"); err != nil {
		t.Fatalf("retry after cancellation: %v", err)
	}
	if err := a.rateLimited(t.Context(), run, "send", 30*time.Second); !errors.As(err, &failure) || failure.Code != "rate_limited" || failure.RetryAfter != 30*time.Second {
		t.Fatalf("rate limit: %v", err)
	}
	if err := a.reserve(t.Context(), run, "send"); err != nil {
		t.Fatalf("safe retry: %v", err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE slack_rate_limit_windows SET started_at=clock_timestamp()-interval '2 hours' WHERE run_id=$1`, run); err != nil {
		t.Fatal(err)
	}
	if err := a.release(t.Context(), run, "send"); err != nil {
		t.Fatal(err)
	}
	if err := a.reserve(t.Context(), run, "send"); !errors.As(err, &failure) || failure.Code != "rate_limit_timeout" || !failure.Permanent {
		t.Fatalf("expired retry: %v", err)
	}
}
