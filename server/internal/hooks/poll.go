package hooks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliottraguin/area/server/internal/engine"
)

type Source struct {
	Service, Capability string
}

type PollRequest struct {
	Parameters map[string]any
	Owner      string
	Tenant     string // Provider workspace of a shared grant, if any.
	Since      time.Time
	Cursor     string
}

type Page struct {
	Occurrences []Occurrence
	Next        string
	More        bool
}

// PollDeferred postpones a read without advancing the cursor or recording
// a failed workflow. River reschedules the same unique job.
type PollDeferred struct{ Delay time.Duration }

func (*PollDeferred) Error() string { return "trigger poll deferred" }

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
	rows, err := s.pool.Query(ctx, `SELECT w.id, n.service, n.type `+activeTrigger+pollDue)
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
	LEFT JOIN shared_oauth_grants g ON g.id=c.shared_grant_id
	WHERE w.enabled AND u.disabled_at IS NULL AND NOT c.reconnect_required
	AND (c.token_ciphertext IS NOT NULL OR NOT g.reconnect_required)`

// Old backoff state does not apply after editing the trigger or renewing consent.
const pollDue = ` AND NOT EXISTS (SELECT FROM hook_poll_backoff b WHERE b.workflow_id=w.id
	AND b.node_id=n.id AND b.version_since=GREATEST(w.enabled_since,c.granted_at)
	AND b.retry_at > clock_timestamp())`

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
	var key string
	err := s.pool.QueryRow(ctx, `SELECT w.user_id, n.id, n.service, n.type,n.params,n.key,COALESCE(g.tenant_id,''),
		GREATEST(w.enabled_since,c.granted_at)`+activeTrigger+pollDue+` AND w.id=$1`, id).
		Scan(&req.Owner, &version.node, &source.Service, &source.Capability, &req.Parameters, &key, &req.Tenant, &version.since)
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
	var failure *engine.NodeError
	if errors.As(err, &failure) && ctx.Err() == nil {
		if dbErr := s.recordFailure(ctx, id, key, version, updated, failure); dbErr != nil {
			return false, dbErr
		}
	}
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
	var grant *string
	err := tx.QueryRow(ctx, `SELECT c.shared_grant_id::text `+activeTrigger+` AND w.id=$1 AND n.id=$2
		AND GREATEST(w.enabled_since,c.granted_at)=$3 FOR SHARE OF c,u`, id, v.node, v.since).Scan(&grant)
	// PostgreSQL cannot lock the nullable side of the outer join. Lock the
	// grant after its connection, as refresh and disconnect do. Another
	// owner may have revoked it while the provider request was in flight.
	if err == nil && grant != nil {
		var active bool
		err = tx.QueryRow(ctx, `SELECT true FROM shared_oauth_grants
			WHERE id=$1 AND NOT reconnect_required FOR SHARE`, *grant).Scan(&active)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleCursor
	}
	return err
}

// One diagnostic per error code and sync interval. A successful poll (even
// an empty page) starts a new interval. Never advance on a failed read.
func (s *Service) recordFailure(ctx context.Context, id, key string, v pollVersion, updated time.Time, f *engine.NodeError) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var current bool
		// A 401 can already have marked the same grant for reconnection.
		err := tx.QueryRow(ctx, `SELECT true FROM workflows w JOIN nodes n ON n.workflow_id=w.id
			JOIN connections c ON c.user_id=w.user_id AND c.service=n.service
			JOIN users u ON u.id=w.user_id
			WHERE w.id=$1 AND w.enabled AND n.id=$2 AND u.disabled_at IS NULL
			AND greatest(w.enabled_since,c.granted_at)=$3
			FOR UPDATE OF w FOR SHARE OF c,u`, id, v.node, v.since).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Read after taking the workflow lock: a successful poll may have
		// committed its cursor while this transaction was waiting for it.
		var advanced bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM hook_cursors WHERE workflow_id=$1 AND updated_at>$2)`, id, updated).Scan(&advanced); err != nil {
			return err
		}
		if advanced {
			return nil
		}
		if f.Permanent {
			// 2, 4, 8, 16, 32, 64, then 128 minutes between attempts.
			_, err = tx.Exec(ctx, `INSERT INTO hook_poll_backoff(workflow_id,node_id,version_since,failures,retry_at)
				VALUES($1,$2,$3,1,clock_timestamp()+interval '2 minutes')
				ON CONFLICT(workflow_id) DO UPDATE SET node_id=EXCLUDED.node_id, version_since=EXCLUDED.version_since,
				failures=CASE WHEN hook_poll_backoff.node_id=EXCLUDED.node_id AND hook_poll_backoff.version_since=EXCLUDED.version_since
				THEN LEAST(hook_poll_backoff.failures+1,7) ELSE 1 END,
				retry_at=clock_timestamp()+interval '2 minutes' * power(2, CASE
				WHEN hook_poll_backoff.node_id=EXCLUDED.node_id AND hook_poll_backoff.version_since=EXCLUDED.version_since
				THEN LEAST(hook_poll_backoff.failures,6) ELSE 0 END)`, id, v.node, v.since)
			if err != nil {
				return err
			}
		}
		external := fmt.Sprintf("poll-error:%s:%d:%d:%s", v.node, v.since.UnixMicro(), updated.UnixMicro(), f.Code)
		var event string
		err = tx.QueryRow(ctx, `INSERT INTO hook_events(workflow_id,external_id,payload)
			VALUES($1,$2,'{}') ON CONFLICT(workflow_id,external_id) DO NOTHING RETURNING id`, id, external).Scan(&event)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return engine.FailTrigger(ctx, tx, id, event, key, f)
	})
}
