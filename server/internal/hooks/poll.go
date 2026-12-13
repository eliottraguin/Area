package hooks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Source struct {
	Service, Capability string
}

type PollRequest struct {
	Owner  string
	Since  time.Time
	Cursor string
}

type Page struct {
	Occurrences []Occurrence
	Next        string
	More        bool
}

type Poller func(context.Context, PollRequest) (Page, error)
type Pollers map[Source]Poller

// Queue is stable across worker instances and does not expose user data.
func (s Source) Queue() string {
	sum := sha256.Sum256([]byte(s.Service + "\x00" + s.Capability))
	return "poll_" + hex.EncodeToString(sum[:12])
}

type PollTarget struct {
	WorkflowID string
	Source     Source
}

// PollTargets selects subscribed, active owners. The queue is derived from
// the source; only workers configured for that source consume its jobs.
func (s *Service) PollTargets(ctx context.Context) ([]PollTarget, error) {
	rows, err := s.pool.Query(ctx, `SELECT w.id, n.service, n.type `+activeTrigger)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []PollTarget
	for rows.Next() {
		var id string
		var source Source
		if err := rows.Scan(&id, &source.Service, &source.Capability); err != nil {
			return nil, err
		}
		targets = append(targets, PollTarget{WorkflowID: id, Source: source})
	}
	return targets, rows.Err()
}

const activeTrigger = `
	FROM workflows w
	JOIN nodes n ON n.workflow_id=w.id AND n.kind='trigger'
	JOIN users u ON u.id=w.user_id
	JOIN connections c ON c.user_id=w.user_id AND c.service=n.service
	WHERE w.enabled AND u.disabled_at IS NULL AND NOT c.reconnect_required
	AND c.token_ciphertext IS NOT NULL`

type pollVersion struct {
	node  string
	since time.Time
}

// Poll commits one bounded page. No locks or database connections are held
// during provider calls. A disable, edit or new consent invalidates an in-flight page.
func (s *Service) Poll(ctx context.Context, id string, pollers Pollers) (bool, error) {
	var req PollRequest
	var source Source
	var version pollVersion
	err := s.pool.QueryRow(ctx, `SELECT w.user_id, n.id, n.service, n.type,
		GREATEST(w.enabled_since,c.granted_at)`+activeTrigger+` AND w.id=$1`, id).
		Scan(&req.Owner, &version.node, &source.Service, &source.Capability, &version.since)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && pollers[source] == nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	req.Since = version.since
	var previous string
	var updated time.Time
	err = s.pool.QueryRow(ctx, `SELECT cursor, updated_at FROM hook_cursors WHERE workflow_id=$1`, id).Scan(&previous, &updated)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if !updated.Before(req.Since) {
		req.Cursor = previous
	}
	page, err := pollers[source](ctx, req)
	if err != nil {
		return false, err
	}
	if page.Next == "" || (page.More && page.Next == req.Cursor) {
		return false, ErrInvalidOccurrence
	}
	move := &cursorMove{previous: previous, next: page.Next, version: &version}
	_, err = s.accept(ctx, id, page.Occurrences, move)
	if errors.Is(err, ErrWorkflowInactive) || errors.Is(err, ErrStaleCursor) {
		return false, nil
	}
	return page.More, err
}

func (v pollVersion) check(ctx context.Context, tx pgx.Tx, id string) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true `+activeTrigger+` AND w.id=$1 AND n.id=$2
		AND GREATEST(w.enabled_since,c.granted_at)=$3 FOR SHARE OF c,u`, id, v.node, v.since).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleCursor
	}
	return err
}
