package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// cacheLifetime is how long an answer is served again.
const cacheLifetime = "30 days"

// CacheKey identifies the work asked from a model: a change of provider, model,
// instructions or input is other work.
func CacheKey(provider, model, instructions, input string) []byte {
	// A list of strings cannot fail to encode, and its parts cannot run into
	// each other.
	encoded, _ := json.Marshal([]string{provider, model, instructions, input})
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// Cache keeps the answers in PostgreSQL, apart for each user.
type Cache struct{ Pool *pgxpool.Pool }

// Get returns a recent answer of this user to the same request, if any.
func (c Cache) Get(ctx context.Context, userID string, key []byte) (string, bool, error) {
	var answer string
	err := c.Pool.QueryRow(ctx, `SELECT answer FROM ai_cache
		WHERE user_id = $1 AND request_hash = $2 AND created_at > clock_timestamp() - $3::interval`,
		userID, key, cacheLifetime).Scan(&answer)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read cached answer: %w", err)
	}
	return answer, true, nil
}

// Put records an answer, and forgets the expired ones of this user.
func (c Cache) Put(ctx context.Context, userID string, key []byte, answer string) error {
	if _, err := c.Pool.Exec(ctx, `DELETE FROM ai_cache
		WHERE user_id = $1 AND created_at <= clock_timestamp() - $2::interval`, userID, cacheLifetime); err != nil {
		return fmt.Errorf("remove expired answers: %w", err)
	}
	if _, err := c.Pool.Exec(ctx, `INSERT INTO ai_cache (user_id, request_hash, answer) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, request_hash) DO UPDATE SET answer = EXCLUDED.answer, created_at = clock_timestamp()`,
		userID, key, answer); err != nil {
		return fmt.Errorf("cache answer: %w", err)
	}
	return nil
}
