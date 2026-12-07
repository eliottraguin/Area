// Package database opens PostgreSQL connections and applies the schema.
//
// Two roles use two connection strings. The migrate role owns the tables and
// runs `area migrate up` once before api and worker start. The runtime role
// used by api and worker can read and write rows but cannot change the
// schema (no DDL, no DROP).
package database

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Environment variables read by this package.
const (
	envURL         = "AREA_DATABASE_URL"
	envMigrateURL  = "AREA_DATABASE_MIGRATE_URL"
	envRuntimeRole = "AREA_DATABASE_RUNTIME_ROLE"
)

// DefaultRuntimeRole is the role granted data access when none is configured.
const DefaultRuntimeRole = "area_app"

// RuntimeURL returns the connection string of the runtime role.
func RuntimeURL() (string, error) { return requiredEnv(envURL) }

// MigrateURL returns the connection string of the migrate role.
func MigrateURL() (string, error) { return requiredEnv(envMigrateURL) }

// RuntimeRole returns the name of the role that migrations grant data access to.
func RuntimeRole() string {
	if role := os.Getenv(envRuntimeRole); role != "" {
		return role
	}
	return DefaultRuntimeRole
}

func requiredEnv(name string) (string, error) {
	v := os.Getenv(name)
	if v == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return v, nil
}

// Open creates a connection pool and checks that the server answers.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

var errEmptyRole = errors.New("runtime role name is empty")
