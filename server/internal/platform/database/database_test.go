package database_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/eliottraguin/area/server/internal/platform/database"
)

// These tests need a real PostgreSQL 18 server and a superuser able to
// create roles and databases:
//
//	AREA_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:55432/postgres
//
// Without it they are skipped. Each test gets its own database and its own
// pair of roles, removed afterwards.

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const password = "test-password"

type env struct {
	migrateURL string // owner of the schema
	runtimeURL string // what api and worker use
	runtime    string // runtime role name
}

func newEnv(t *testing.T) env {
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

	suffix := randomSuffix(t)
	dbName, migrate, runtime := "area_t_"+suffix, "area_m_"+suffix, "area_r_"+suffix
	for _, s := range []string{
		"CREATE ROLE " + migrate + " LOGIN PASSWORD '" + password + "'",
		"CREATE ROLE " + runtime + " LOGIN PASSWORD '" + password + "'",
		"CREATE DATABASE " + dbName + " OWNER " + migrate,
	} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() {
		for _, s := range []string{
			"DROP DATABASE IF EXISTS " + dbName + " WITH (FORCE)",
			"DROP ROLE IF EXISTS " + runtime,
			"DROP ROLE IF EXISTS " + migrate,
		} {
			if _, err := admin.Exec(ctx, s); err != nil {
				t.Errorf("cleanup %s: %v", s, err)
			}
		}
		admin.Close()
	})

	return env{
		migrateURL: withCredentials(t, adminURL, migrate, dbName),
		runtimeURL: withCredentials(t, adminURL, runtime, dbName),
		runtime:    runtime,
	}
}

func randomSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func withCredentials(t *testing.T, base, user, db string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(user, password)
	u.Path = "/" + db
	// pgx applies query parameters after the URL fields, so these keys would
	// silently send the test back to the admin database and user.
	query := u.Query()
	for _, key := range []string{"user", "password", "dbname", "database"} {
		query.Del(key)
	}
	u.RawQuery = query.Encode()
	return u.String()
}

// migrated returns an environment whose schema is up to date, and a pool for
// each role.
func migrated(t *testing.T) (e env, owner, app *pgxpool.Pool) {
	t.Helper()
	e = newEnv(t)
	ctx := context.Background()
	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	owner = open(t, e.migrateURL)
	app = open(t, e.runtimeURL)
	return e, owner, app
}

func open(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func mustExec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func scalar[T any](t *testing.T, pool *pgxpool.Pool, query string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

// seedWorkflow inserts a user and one of its workflows, and returns their ids.
func seedWorkflow(t *testing.T, pool *pgxpool.Pool, email string) (userID, workflowID string) {
	t.Helper()
	userID = scalar[string](t, pool, `INSERT INTO users (email) VALUES ($1) RETURNING id`, email)
	workflowID = scalar[string](t, pool,
		`INSERT INTO workflows (user_id, name) VALUES ($1, 'w') RETURNING id`, userID)
	return userID, workflowID
}

func TestMigrateUpOnEmptyDatabaseTwice(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatalf("first run: %v", err)
	}
	owner := open(t, e.migrateURL)
	before := scalar[int](t, owner, `SELECT count(*) FROM goose_db_version`)

	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if after := scalar[int](t, owner, `SELECT count(*) FROM goose_db_version`); after != before {
		t.Errorf("second run recorded migrations again: %d rows, then %d", before, after)
	}

	for _, table := range []string{
		"users", "external_identities", "oidc_flows", "oidc_tickets", "sessions", "connections", "workflows",
		"nodes", "edges", "hook_events", "hook_cursors", "runs", "run_checkpoints", "worker_heartbeat", "river_job", "ai_cache",
	} {
		if !scalar[bool](t, owner, `SELECT to_regclass($1) IS NOT NULL`, "public."+table) {
			t.Errorf("table %s is missing", table)
		}
	}
}

func TestMigrateUpConcurrentRunners(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- database.MigrateUp(context.Background(), e.migrateURL, e.runtime, quiet)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent MigrateUp: %v", err)
		}
	}
}

func TestRuntimeRoleCanOperateButNotChangeSchema(t *testing.T) {
	_, _, app := migrated(t)
	ctx := context.Background()

	// Intended operations.
	_, workflowID := seedWorkflow(t, app, "ada@example.test")
	mustExec(t, app, `UPDATE workflows SET enabled = true WHERE id = $1`, workflowID)
	mustExec(t, app, `INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'e1', '{}')`, workflowID)
	if n := scalar[int](t, app, `SELECT count(*) FROM river_job`); n != 0 {
		t.Errorf("river_job should be readable and empty, got %d", n)
	}
	mustExec(t, app, `DELETE FROM workflows WHERE id = $1`, workflowID)

	// Forbidden operations.
	forbidden := map[string]string{
		"drop a table":           `DROP TABLE users`,
		"create a table":         `CREATE TABLE intruder (id int)`,
		"truncate":               `TRUNCATE users CASCADE`,
		"alter a table":          `ALTER TABLE users ADD COLUMN x int`,
		"read goose bookkeeping": `SELECT 1 FROM goose_db_version`,
	}
	for name, stmt := range forbidden {
		if _, err := app.Exec(ctx, stmt); sqlState(err) != "42501" && sqlState(err) != "42P07" {
			t.Errorf("runtime role must not %s: got %v", name, err)
		}
	}
}

func TestDuplicateHookEventsAreRejectedUnderConcurrency(t *testing.T) {
	_, _, app := migrated(t)
	_, workflowID := seedWorkflow(t, app, "ada@example.test")

	const workers = 32
	var inserted atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tag, err := app.Exec(context.Background(), `
				INSERT INTO hook_events (workflow_id, external_id, payload)
				VALUES ($1, 'mail-42', '{"subject":"hi"}')
				ON CONFLICT (workflow_id, external_id) DO NOTHING`, workflowID)
			if err != nil {
				t.Errorf("insert: %v", err)
				return
			}
			inserted.Add(int32(tag.RowsAffected()))
		}()
	}
	close(start)
	wg.Wait()

	if got := inserted.Load(); got != 1 {
		t.Errorf("%d workers inserted the event, want exactly 1", got)
	}
	if n := scalar[int](t, app, `SELECT count(*) FROM hook_events WHERE workflow_id = $1`, workflowID); n != 1 {
		t.Errorf("%d rows stored, want 1", n)
	}

	// Without ON CONFLICT the database refuses the duplicate.
	_, err := app.Exec(context.Background(),
		`INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'mail-42', '{}')`, workflowID)
	if sqlState(err) != "23505" {
		t.Errorf("duplicate insert: got %v, want unique_violation", err)
	}

	// The same external id is a different event in another workflow.
	_, otherWorkflow := seedWorkflow(t, app, "grace@example.test")
	mustExec(t, app,
		`INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'mail-42', '{}')`, otherWorkflow)
}

func TestOwnershipAndShapeConstraints(t *testing.T) {
	_, _, app := migrated(t)
	ctx := context.Background()
	const missing = "019a0000-0000-7000-8000-000000000000"

	userA, workflowA := seedWorkflow(t, app, "a@example.test")
	_, workflowB := seedWorkflow(t, app, "b@example.test")
	nodeA1 := scalar[string](t, app,
		`INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'n1', 'trigger', 'x') RETURNING id`, workflowA)
	nodeA2 := scalar[string](t, app,
		`INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'n2', 'reaction', 'y') RETURNING id`, workflowA)
	nodeB1 := scalar[string](t, app,
		`INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'n1', 'trigger', 'x') RETURNING id`, workflowB)
	eventB := scalar[string](t, app,
		`INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'e', '{}') RETURNING id`, workflowB)

	cases := []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{"workflow of an unknown user", `INSERT INTO workflows (user_id, name) VALUES ($1, 'w')`, []any{missing}, "23503"},
		{"connection of an unknown user", `INSERT INTO connections (user_id, service) VALUES ($1, 'github')`, []any{missing}, "23503"},
		{"session of an unknown user", `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, '\x01', now())`, []any{missing}, "23503"},
		{"node in an unknown workflow", `INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'k', 'trigger', 't')`, []any{missing}, "23503"},
		{"edge across two workflows", `INSERT INTO edges (workflow_id, from_node_id, to_node_id) VALUES ($1, $2, $3)`, []any{workflowA, nodeA1, nodeB1}, "23503"},
		{"run with the event of another workflow", `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2)`, []any{workflowA, eventB}, "23503"},
		{"checkpoint of an unknown run", `INSERT INTO run_checkpoints (run_id, node_key, status) VALUES ($1, 'n1', 'succeeded')`, []any{missing}, "23503"},
		{"second connection to the same service", `INSERT INTO connections (user_id, service) VALUES ($1, 'github'), ($1, 'github')`, []any{userA}, "23505"},
		{"same email in another case", `INSERT INTO users (email) VALUES ('A@EXAMPLE.TEST')`, nil, "23505"},
		{"same external identity twice", `INSERT INTO external_identities (user_id, provider, subject) VALUES ($1, 'google', 's'), ($1, 'google', 's')`, []any{userA}, "23505"},
		{"duplicate node key", `INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'n1', 'reaction', 't')`, []any{workflowA}, "23505"},
		{"params that are not an object", `INSERT INTO nodes (workflow_id, key, kind, type, params) VALUES ($1, 'k', 'reaction', 't', '[1]')`, []any{workflowA}, "23514"},
		{"unknown node kind", `INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'k', 'loop', 't')`, []any{workflowA}, "23514"},
		{"unknown role", `INSERT INTO users (email, role) VALUES ('r@example.test', 'root')`, nil, "23514"},
		{"self loop", `INSERT INTO edges (workflow_id, from_node_id, to_node_id) VALUES ($1, $2, $2)`, []any{workflowA, nodeA1}, "23514"},
		{"unknown run status", `INSERT INTO runs (workflow_id, event_id, status) VALUES ($1, $2, 'weird')`, []any{workflowB, eventB}, "23514"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := app.Exec(ctx, c.query, c.args...)
			if got := sqlState(err); got != c.want {
				t.Errorf("SQLSTATE = %q (%v), want %q", got, err, c.want)
			}
		})
	}

	// A valid edge inside one workflow, and a duplicate of it.
	mustExec(t, app, `INSERT INTO edges (workflow_id, from_node_id, to_node_id) VALUES ($1, $2, $3)`, workflowA, nodeA1, nodeA2)
	_, err := app.Exec(ctx, `INSERT INTO edges (workflow_id, from_node_id, to_node_id) VALUES ($1, $2, $3)`, workflowA, nodeA1, nodeA2)
	if sqlState(err) != "23505" {
		t.Errorf("duplicate edge: got %v, want unique_violation", err)
	}
}

func TestDeletingAUserDeletesEverythingTheyOwn(t *testing.T) {
	_, _, app := migrated(t)
	userID, workflowID := seedWorkflow(t, app, "ada@example.test")
	mustExec(t, app, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, '\x02', now())`, userID)
	mustExec(t, app, `INSERT INTO connections (user_id, service) VALUES ($1, 'github')`, userID)
	mustExec(t, app, `INSERT INTO nodes (workflow_id, key, kind, type) VALUES ($1, 'n1', 'trigger', 't')`, workflowID)
	eventID := scalar[string](t, app,
		`INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'e', '{}') RETURNING id`, workflowID)
	runID := scalar[string](t, app, `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2) RETURNING id`, workflowID, eventID)
	mustExec(t, app, `INSERT INTO run_checkpoints (run_id, node_key, status) VALUES ($1, 'n1', 'succeeded')`, runID)

	// A single run per event.
	_, err := app.Exec(context.Background(), `INSERT INTO runs (workflow_id, event_id) VALUES ($1, $2)`, workflowID, eventID)
	if sqlState(err) != "23505" {
		t.Errorf("second run for one event: got %v, want unique_violation", err)
	}

	mustExec(t, app, `DELETE FROM users WHERE id = $1`, userID)
	for _, table := range []string{"sessions", "connections", "workflows", "nodes", "hook_events", "runs", "run_checkpoints"} {
		if n := scalar[int](t, app, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s still holds %d rows after the user was deleted", table, n)
		}
	}
}

// Upgrade from the previous schema: the database is at version 4, holds data,
// then the latest migration is applied. Data survives, and statements written
// for the previous release keep working (rollback compatibility window).
func TestUpgradeFromPreviousSchema(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	owner := open(t, e.migrateURL)
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, database.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("apply the previous schema: %v", err)
	}
	if v, err := provider.GetDBVersion(ctx); err != nil || v != 4 {
		t.Fatalf("version = %d, %v; want 4", v, err)
	}
	if hasTable(t, db, "runs") {
		t.Fatal("previous schema must not contain runs yet")
	}

	userID, workflowID := seedWorkflow(t, owner, "ada@example.test")
	mustExec(t, owner, `INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'old', '{"k":1}')`, workflowID)

	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if !hasTable(t, db, "runs") {
		t.Error("upgrade did not create runs")
	}
	if n := scalar[int](t, owner, `SELECT count(*) FROM hook_events WHERE workflow_id = $1 AND payload = '{"k":1}'`, workflowID); n != 1 {
		t.Errorf("event written before the upgrade: %d rows, want 1", n)
	}
	if n := scalar[int](t, owner, `SELECT count(*) FROM users WHERE id = $1`, userID); n != 1 {
		t.Errorf("user written before the upgrade: %d rows, want 1", n)
	}

	// Release N-1 knows nothing of runs: its statements still apply.
	mustExec(t, owner, `INSERT INTO hook_events (workflow_id, external_id, payload) VALUES ($1, 'new', '{}')`, workflowID)
	mustExec(t, owner, `UPDATE workflows SET enabled = true WHERE id = $1`, workflowID)
}

func hasTable(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var ok bool
	if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, "public."+name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestRuntimeURLRequiresTheEnvironment(t *testing.T) {
	t.Setenv("AREA_DATABASE_URL", "")
	if _, err := database.RuntimeURL(); err == nil {
		t.Error("RuntimeURL accepted an empty AREA_DATABASE_URL")
	}
	t.Setenv("AREA_DATABASE_RUNTIME_ROLE", "")
	if got := database.RuntimeRole(); got != database.DefaultRuntimeRole {
		t.Errorf("RuntimeRole = %q, want %q", got, database.DefaultRuntimeRole)
	}
}

func TestOIDCUpgradePreservesOwners(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	owner := open(t, e.migrateURL)
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, database.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 24); err != nil {
		t.Fatal(err)
	}

	user, _ := seedWorkflow(t, owner, "owner@example.test")
	mustExec(t, owner, `INSERT INTO external_identities (user_id, provider, subject) VALUES ($1, 'google', 'legacy')`, user)
	if _, err := provider.Up(ctx); err == nil {
		t.Fatal("automatic trust of legacy provider label")
	}
	if n := scalar[int](t, owner, `SELECT count(*) FROM external_identities WHERE user_id = $1 AND provider = 'google'`, user); n != 1 {
		t.Fatal("failed upgrade changed a legacy identity")
	}

	// Simulate an operator verifying the source of the legacy row.
	mustExec(t, owner, `UPDATE external_identities SET provider = 'https://accounts.google.com' WHERE user_id = $1`, user)
	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatal(err)
	}
	app := open(t, e.runtimeURL)
	if got := scalar[string](t, app, `SELECT user_id::text FROM external_identities WHERE provider = 'https://accounts.google.com' AND subject = 'legacy'`); got != user {
		t.Fatal("upgrade changed the identity owner")
	}
	if _, err := app.Exec(ctx, `INSERT INTO external_identities (user_id, provider, subject) VALUES ($1, 'https://accounts.google.com', 'different')`, user); sqlState(err) != "23505" {
		t.Fatalf("expected one Google identity per user, got %v", err)
	}
}

func TestGmailUpgradePreservesExistingRuns(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	owner := open(t, e.migrateURL)
	db := stdlib.OpenDBFromPool(owner)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, database.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	user, workflow := seedWorkflow(t, owner, "mail@example.test")
	event := scalar[string](t, owner, `INSERT INTO hook_events(workflow_id,external_id,payload) VALUES ($1,'message','{}') RETURNING id`, workflow)
	run := scalar[string](t, owner, `INSERT INTO runs(workflow_id,event_id) VALUES ($1,$2) RETURNING id`, workflow, event)
	if err := database.MigrateUp(ctx, e.migrateURL, e.runtime, quiet); err != nil {
		t.Fatal(err)
	}
	app := open(t, e.runtimeURL)
	mustExec(t, app, `INSERT INTO gmail_message_attempts(run_id,node_key) VALUES($1,'reply')`, run)
	mustExec(t, app, `INSERT INTO gmail_rate_limit_windows(run_id,node_key) VALUES($1,'reply')`, run)
	mustExec(t, app, `DELETE FROM users WHERE id=$1`, user)
	if scalar[bool](t, app, `SELECT EXISTS (SELECT FROM gmail_message_attempts) OR EXISTS (SELECT FROM gmail_rate_limit_windows)`) {
		t.Fatal("account deletion left Gmail delivery records")
	}
}
