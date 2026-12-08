package worker_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/eliottraguin/area/server/internal/platform/database"
	"github.com/eliottraguin/area/server/internal/worker"
)

// Needs AREA_TEST_DATABASE_URL, a PostgreSQL 18 superuser (see
// docs/guides/database.md). Skipped without it.

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// runtimeURL provisions a database and its two roles like the Compose stack
// does, migrates it, and returns the runtime role's URL.
func runtimeURL(t *testing.T) string {
	t.Helper()
	adminURL := os.Getenv("AREA_TEST_DATABASE_URL")
	if adminURL == "" {
		t.Skip("AREA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect as admin: %v", err)
	}
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(b)
	db, migrate, runtime := "area_t_"+suffix, "area_m_"+suffix, "area_r_"+suffix
	const password = "test-password"
	for _, s := range []string{
		"CREATE ROLE " + migrate + " LOGIN PASSWORD '" + password + "'",
		"CREATE ROLE " + runtime + " LOGIN PASSWORD '" + password + "'",
		"CREATE DATABASE " + db + " OWNER " + migrate,
	} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() {
		for _, s := range []string{
			"DROP DATABASE IF EXISTS " + db + " WITH (FORCE)",
			"DROP ROLE IF EXISTS " + runtime,
			"DROP ROLE IF EXISTS " + migrate,
		} {
			if _, err := admin.Exec(ctx, s); err != nil {
				t.Errorf("cleanup %s: %v", s, err)
			}
		}
		admin.Close()
	})

	as := func(user string) string {
		u, err := url.Parse(adminURL)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(user, password)
		u.Path = "/" + db
		q := u.Query()
		for _, k := range []string{"user", "password", "dbname", "database"} {
			q.Del(k)
		}
		u.RawQuery = q.Encode()
		return u.String()
	}
	if err := database.MigrateUp(ctx, as(migrate), runtime, quiet); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	return as(runtime)
}

// The runtime role alone, without the migration bookkeeping tables, must be
// enough for River to start, work a job and stop.
func TestWorkerRunsAJobAsTheRuntimeRole(t *testing.T) {
	ctx := context.Background()
	pool, err := database.Open(ctx, runtimeURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	client, err := worker.NewClient(pool, quiet, [32]byte{1}, func(context.Context, string, string, time.Time) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	completed, cancelSub := client.Subscribe(river.EventKindJobCompleted)
	defer cancelSub()

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- worker.Run(runCtx, client) }()

	if _, err := client.Insert(ctx, worker.NoopArgs{}, nil); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	select {
	case ev := <-completed:
		if ev.Job.Kind != "noop" {
			t.Fatalf("completed job kind = %q, want noop", ev.Job.Kind)
		}
	case err := <-done:
		t.Fatalf("worker stopped early: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("the job was not worked within 15s")
	}

	stop()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
}
