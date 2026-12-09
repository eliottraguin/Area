// Package dbtest provisions throwaway PostgreSQL databases for tests.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/platform/database"
)

// New creates a migrated database with its two roles, like the Compose stack
// does, removed after the test. It returns the connection strings of the
// migrate role (owner of the schema) and of the runtime role.
//
// It needs AREA_TEST_DATABASE_URL, a PostgreSQL 18 superuser (see
// docs/guides/database.md); the test is skipped without it.
func New(t *testing.T) (ownerURL, runtimeURL string) {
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
	db, owner, runtime := "area_t_"+suffix, "area_m_"+suffix, "area_r_"+suffix
	const password = "test-password"

	t.Cleanup(func() {
		for _, s := range []string{
			"DROP DATABASE IF EXISTS " + db + " WITH (FORCE)",
			"DROP ROLE IF EXISTS " + runtime,
			"DROP ROLE IF EXISTS " + owner,
		} {
			if _, err := admin.Exec(ctx, s); err != nil {
				t.Errorf("cleanup %s: %v", s, err)
			}
		}
		admin.Close()
	})
	for _, s := range []string{
		"CREATE ROLE " + owner + " LOGIN PASSWORD '" + password + "'",
		"CREATE ROLE " + runtime + " LOGIN PASSWORD '" + password + "'",
		"CREATE DATABASE " + db + " OWNER " + owner,
	} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}

	as := func(user string) string {
		u, err := url.Parse(adminURL)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(user, password)
		u.Path = "/" + db
		// pgx applies query parameters after the URL fields.
		q := u.Query()
		for _, k := range []string{"user", "password", "dbname", "database"} {
			q.Del(k)
		}
		u.RawQuery = q.Encode()
		return u.String()
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := database.MigrateUp(ctx, as(owner), runtime, quiet); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}
	return as(owner), as(runtime)
}
