package slack

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliottraguin/area/server/internal/hooks"
)

// The strictest conversations.history tier permits one request per minute.
// Reserve before HTTP, across all owners and worker processes. PostgreSQL
// supplies the clock and releases the row lock before we contact Slack.
func (s channelSource) reserveHistory(ctx context.Context, workspace string) error {
	tag, err := s.access.Pool.Exec(ctx, `INSERT INTO slack_history_quota AS q (workspace,next_read_at)
		VALUES ($1,clock_timestamp()+interval '1 minute')
		ON CONFLICT (workspace) DO UPDATE SET next_read_at=clock_timestamp()+interval '1 minute'
		WHERE q.next_read_at <= clock_timestamp()`, workspace)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var seconds float64
	err = s.access.Pool.QueryRow(ctx, `SELECT extract(epoch from next_read_at-clock_timestamp())::float8
		FROM slack_history_quota WHERE workspace=$1`, workspace).Scan(&seconds)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return &hooks.PollDeferred{Delay: max(time.Second, time.Duration(seconds*float64(time.Second)))}
}

func (s channelSource) deferHistory(ctx context.Context, workspace string, delay time.Duration) error {
	_, err := s.access.Pool.Exec(ctx, `UPDATE slack_history_quota SET
		next_read_at=greatest(next_read_at,clock_timestamp()+make_interval(secs => $2))
		WHERE workspace=$1`, workspace, delay.Seconds())
	if err != nil {
		return err
	}
	return &hooks.PollDeferred{Delay: max(time.Minute, delay)}
}
