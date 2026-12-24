package effects_test

import (
	"errors"
	"testing"
	"time"

	"github.com/eliottraguin/area/server/connectors/internal/effects"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

func TestStoresPreserveProviderReservations(t *testing.T) {
	_, runtimeURL := dbtest.New(t)
	pool, err := database.Open(t.Context(), runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var run string
	if err := pool.QueryRow(t.Context(), `WITH u AS (INSERT INTO users(email) VALUES ('effects@example.test') RETURNING id),
		w AS (INSERT INTO workflows(user_id,name) SELECT id,'test' FROM u RETURNING id),
		e AS (INSERT INTO hook_events(workflow_id,external_id,payload) SELECT id,'event','{}' FROM w RETURNING id,workflow_id)
		INSERT INTO runs(workflow_id,event_id) SELECT workflow_id,id FROM e RETURNING id`).Scan(&run); err != nil {
		t.Fatal(err)
	}
	github := effects.New(pool, "github_issue_attempts", "github_rate_limit_windows")
	slack := effects.New(pool, "slack_message_attempts", "slack_rate_limit_windows")
	gmail := effects.New(pool, "gmail_message_attempts", "gmail_rate_limit_windows")
	for _, store := range []effects.Store{github, slack, gmail} {
		if err := store.Reserve(t.Context(), run, "send"); err != nil {
			t.Fatal(err)
		}
		if err := store.Reserve(t.Context(), run, "send"); !errors.Is(err, effects.ErrAlreadyAttempted) {
			t.Fatalf("duplicate reservation: %v", err)
		}
		if err := store.RateLimited(t.Context(), run, "send", time.Second); err != nil {
			t.Fatal(err)
		}
		if err := store.Reserve(t.Context(), run, "send"); err != nil {
			t.Fatalf("safe retry after rate limit: %v", err)
		}
		if err := store.RateLimited(t.Context(), run, "send", time.Hour+time.Second); !errors.Is(err, effects.ErrWindowExpired) {
			t.Fatalf("rate limit beyond budget: %v", err)
		}
	}
}
