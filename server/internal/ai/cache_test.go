package ai_test

import (
	"bytes"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/platform/database/dbtest"
)

func TestCacheKey(t *testing.T) {
	key := ai.CacheKey("claude", "m", "rules", "text")
	if !bytes.Equal(key, ai.CacheKey("claude", "m", "rules", "text")) {
		t.Fatal("the same work has two keys")
	}
	for _, other := range [][]byte{
		ai.CacheKey("openai", "m", "rules", "text"), ai.CacheKey("claude", "n", "rules", "text"),
		ai.CacheKey("claude", "m", "other", "text"), ai.CacheKey("claude", "m", "rules", "texts"),
		ai.CacheKey("claude", "m", "rulest", "ext"),
	} {
		if bytes.Equal(key, other) {
			t.Fatal("different work shares a key")
		}
	}
}

func TestCacheIsPerUserAndExpires(t *testing.T) {
	ownerURL, runtimeURL := dbtest.New(t)
	open := func(url string) *pgxpool.Pool {
		pool, err := pgxpool.New(t.Context(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		return pool
	}
	owner, cache := open(ownerURL), ai.Cache{Pool: open(runtimeURL)}
	var first, second string
	for email, id := range map[string]*string{"a@example.test": &first, "b@example.test": &second} {
		if err := owner.QueryRow(t.Context(), `INSERT INTO users (email) VALUES ($1) RETURNING id::text`, email).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	key := ai.CacheKey("claude", "m", "rules", "text")
	expect := func(user, want string) {
		t.Helper()
		answer, found, err := cache.Get(t.Context(), user, key)
		if err != nil || found != (want != "") || answer != want {
			t.Fatalf("got %q %t %v, want %q", answer, found, err, want)
		}
	}
	expect(first, "")
	for _, answer := range []string{"one", "two"} {
		if err := cache.Put(t.Context(), first, key, answer); err != nil {
			t.Fatal(err)
		}
		expect(first, answer)
	}
	expect(second, "")
	if _, err := owner.Exec(t.Context(), `UPDATE ai_cache SET created_at = now() - interval '31 days'`); err != nil {
		t.Fatal(err)
	}
	expect(first, "")
	if err := cache.Put(t.Context(), first, key, "three"); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := owner.QueryRow(t.Context(), `SELECT count(*) FROM ai_cache`).Scan(&left); err != nil || left != 0 {
		t.Fatal("deleting an account left its answers", left, err)
	}
}
