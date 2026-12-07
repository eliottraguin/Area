package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Session struct {
	ExpiresAt time.Time
	RevokedAt *time.Time
}

func (s Session) ValidAt(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt)
}

func (s Session) ValidSession() bool {
	return s.ValidAt(time.Now())
}

var ErrInvalidSession = errors.New("invalid session")

func ValidateSession(ctx context.Context, pool *pgxpool.Pool, token string, now time.Time) (string, error) {
	if token == "" {
		return "", ErrInvalidSession
	}

	hash := sha256.Sum256([]byte(token))
	userID, session, err := FindSession(ctx, pool, hash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrInvalidSession
	}
	if err != nil {
		return "", err
	}
	if !session.ValidAt(now) {
		return "", ErrInvalidSession
	}
	return userID, nil
}
