package database

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// migrationLockKey identifies the advisory lock held while migrating.
const migrationLockKey = 0x41524541 // "AREA"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations is the versioned schema of the business tables. River keeps its
// own tables and versions (see MigrateUp).
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	return sub
}

// MigrateUp brings the database to the latest schema, as the migrate role:
//
//  1. the business tables, with goose;
//  2. the River queue tables, with rivermigrate;
//  3. data access for runtimeRole on every table.
//
// It is safe to run twice, and safe to run from several containers at once:
// every phase runs under one PostgreSQL advisory lock, so a second runner
// waits, then finds nothing left to do.
func MigrateUp(ctx context.Context, url, runtimeRole string, logger *slog.Logger) error {
	if runtimeRole == "" {
		return errEmptyRole
	}
	pool, err := Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	// The lock is tied to this connection and released with it, even if the
	// process dies. GRANT in particular fails with "tuple concurrently
	// updated" when two runners execute it together. The connection lives
	// outside the pool, so a pool limited to one connection (pool_max_conns=1)
	// cannot deadlock waiting for a connection that the lock holds.
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("lock connection: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLockKey)
	}()

	if err := migrateBusiness(ctx, pool, logger); err != nil {
		return err
	}
	if err := migrateRiver(ctx, pool, logger); err != nil {
		return err
	}
	if err := grantRuntime(ctx, pool, runtimeRole); err != nil {
		return err
	}
	logger.Info("grants applied", "role", runtimeRole)
	return nil
}

func migrateBusiness(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, Migrations())
	if err != nil {
		return fmt.Errorf("migration provider: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	for _, r := range results {
		logger.Info("migration applied", "version", r.Source.Version, "file", r.Source.Path, "duration", r.Duration)
	}
	if len(results) == 0 {
		logger.Info("schema already up to date")
	}
	return nil
}

func migrateRiver(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("river migrator: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("apply river migrations: %w", err)
	}
	for _, v := range res.Versions {
		logger.Info("river migration applied", "version", v.Version)
	}
	return nil
}

// grantRuntime gives the runtime role the data operations it needs and
// nothing else: no DDL, no TRUNCATE, and no ownership. It is re-run after
// every migration so that new tables are covered, and it is idempotent.
func grantRuntime(ctx context.Context, pool *pgxpool.Pool, role string) error {
	r := pgx.Identifier{role}.Sanitize()
	statements := []string{
		"GRANT USAGE ON SCHEMA public TO " + r,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + r,
		"GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO " + r,
		// The migration bookkeeping tables are not the application's business.
		"REVOKE ALL ON goose_db_version, river_migration FROM " + r,
	}
	// One transaction: the table grant and the bookkeeping revocation become
	// visible together, and a failure in between leaves nothing granted.
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin grants to %s: %w", role, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	for _, s := range statements {
		if _, err := tx.Exec(ctx, s); err != nil {
			return fmt.Errorf("grant to %s: %w", role, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit grants to %s: %w", role, err)
	}
	return nil
}
