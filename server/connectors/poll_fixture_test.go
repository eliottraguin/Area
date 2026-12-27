package connectors_test

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"golang.org/x/oauth2"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
	"github.com/eliottraguin/area/server/internal/worker"
)

const pollSession = "poll-session"

type pollFixture struct {
	pool   *pgxpool.Pool
	key    [32]byte
	cfg    connectors.Runtime
	events *hooks.Service
	user   string
}

func newPollFixture(t *testing.T, service string, token *oauth2.Token) pollFixture {
	t.Helper()
	_, runtimeURL := dbtest.New(t)
	ctx := t.Context()
	pool, err := database.Open(ctx, runtimeURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	key := [32]byte{9}
	cfg := testRuntime(t, pool, key)
	events, err := hooks.NewService(pool, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(pollSession))
	var auth connections.Authorization
	err = pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email) VALUES ('poll@example.test') RETURNING id)
 INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$1,now()+interval '1 hour' FROM u RETURNING user_id,id`, hash[:]).Scan(&auth.UserID, &auth.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := connections.StoreToken(ctx, pool, key, auth, service, token); err != nil {
		t.Fatal(err)
	}
	return pollFixture{pool, key, cfg, events, auth.UserID}
}

// Each call starts a fresh River client and waits for the expected job to finish.
func (f pollFixture) runUntil(t *testing.T, ctx context.Context, kind string, want river.EventKind) {
	t.Helper()
	jobs, err := worker.NewClient(f.pool, slog.New(slog.DiscardHandler), f.key, nil, f.cfg.Config, f.cfg.Pollers, worker.DefaultMaxWorkers)
	if err != nil {
		t.Fatal(err)
	}
	done, cancel := jobs.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobCancelled, river.EventKindJobSnoozed)
	defer cancel()
	if err := jobs.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := jobs.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case event := <-done:
			if event.Job.Kind == kind && event.Kind == want {
				return
			}
			if event.Kind != river.EventKindJobCompleted || event.Job.Kind == kind {
				t.Fatalf("unexpected %s for %s: %v", event.Kind, event.Job.Kind, event.Job.Errors)
			}
		case <-timeout:
			t.Fatalf("worker timeout waiting for %s", kind)
		}
	}
}
