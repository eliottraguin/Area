// Package hooks accepts the occurrences detected by polling or webhooks and
// turns each of them into one workflow run.
//
// The caller is trusted: a webhook handler verifies the provider's signature
// before calling Accept. A nil error means the transaction committed, so the
// caller may then acknowledge the delivery. After an error it must not, and the
// occurrence must be delivered or polled again.
//
// An error before the commit stored nothing. An error from the commit itself is
// uncertain: PostgreSQL may have committed and the answer been lost. Retrying is
// safe either way, since a stored occurrence comes back as a duplicate. A poller
// must read Cursor again first: if the commit went through, the cursor has moved
// and AcceptPoll with the old value returns ErrStaleCursor.
package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/workflows"
)

var (
	// ErrWorkflowInactive means the workflow is disabled or does not exist.
	ErrWorkflowInactive = errors.New("workflow is disabled or does not exist")
	// ErrInvalidOccurrence means the occurrence cannot be stored as it is.
	ErrInvalidOccurrence = errors.New("invalid occurrence")
	// ErrStaleCursor means another poll moved the cursor first.
	ErrStaleCursor = errors.New("polling cursor has moved")
)

// Occurrence is one event of a provider, as seen by one workflow.
type Occurrence struct {
	// ExternalID is the provider's identifier of the occurrence. It must be
	// the same on every delivery: it is what deduplicates them.
	ExternalID string
	// Payload is the JSON object the workflow's templates read. Characters
	// that PostgreSQL cannot store are removed or replaced.
	Payload json.RawMessage
	// OccurredAt is the provider's time, zero when it gives none.
	OccurredAt time.Time
}

// Receipt says what accepting an occurrence did.
type Receipt struct {
	// Duplicate means the occurrence was already accepted: nothing was
	// created, and EventID and RunID are empty.
	Duplicate bool
	EventID   string
	RunID     string
}

// Service accepts occurrences. It keeps no state of its own, so any process
// can be restarted or replicated.
type Service struct {
	pool   *pgxpool.Pool
	jobs   *river.Client[pgx.Tx]
	logger *slog.Logger
}

// NewService returns a Service over the runtime role's pool. Its River client
// only inserts jobs; the worker process executes them.
func NewService(pool *pgxpool.Pool, logger *slog.Logger) (*Service, error) {
	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("river client: %w", err)
	}
	return &Service{pool: pool, jobs: jobs, logger: logger}, nil
}

// Accept stores one occurrence with its run and job, as a webhook does.
func (s *Service) Accept(ctx context.Context, workflowID string, o Occurrence) (Receipt, error) {
	receipts, err := s.accept(ctx, workflowID, []Occurrence{o}, nil)
	if err != nil {
		return Receipt{}, err
	}
	return receipts[0], nil
}

// Cursor returns where polling resumes for the workflow, "" before the first
// poll.
func (s *Service) Cursor(ctx context.Context, workflowID string) (string, error) {
	var cursor string
	err := s.pool.QueryRow(ctx, `SELECT cursor FROM hook_cursors WHERE workflow_id = $1`, workflowID).Scan(&cursor)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read cursor: %w", err)
	}
	return cursor, nil
}

// AcceptPoll stores the occurrences of one poll and moves the cursor from
// previous (the value Cursor returned before polling) to next, all in one
// transaction. Receipts are in the order of the occurrences.
func (s *Service) AcceptPoll(ctx context.Context, workflowID, previous, next string, occurrences []Occurrence) ([]Receipt, error) {
	if next == "" {
		return nil, fmt.Errorf("%w: empty cursor", ErrInvalidOccurrence)
	}
	return s.accept(ctx, workflowID, occurrences, &cursorMove{previous: previous, next: next})
}

type cursorMove struct {
	previous, next string
	version        *pollVersion
}

func (s *Service) accept(ctx context.Context, workflowID string, occurrences []Occurrence, move *cursorMove) ([]Receipt, error) {
	cleaned := make([]Occurrence, len(occurrences))
	for i, o := range occurrences {
		c, err := o.clean()
		if err != nil {
			return nil, err
		}
		cleaned[i] = c
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	enabled, err := workflows.LockEnabled(ctx, tx, workflowID)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, ErrWorkflowInactive
	}
	if move != nil && move.version != nil {
		if err := move.version.check(ctx, tx, workflowID); err != nil {
			return nil, err
		}
	}

	receipts := make([]Receipt, 0, len(cleaned))
	for _, o := range cleaned {
		receipt, err := s.store(ctx, tx, workflowID, o)
		if err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	if move != nil {
		if err := moveCursor(ctx, tx, workflowID, *move); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hook_poll_backoff WHERE workflow_id=$1`, workflowID); err != nil {
			return nil, fmt.Errorf("clear poll backoff: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	// Logged after the commit, with identifiers only: the payload and the
	// provider's identifier can hold personal data.
	for _, r := range receipts {
		if r.Duplicate {
			s.logger.InfoContext(ctx, "duplicate occurrence ignored", "workflow_id", workflowID)
			continue
		}
		s.logger.InfoContext(ctx, "occurrence accepted",
			"workflow_id", workflowID, "event_id", r.EventID, "run_id", r.RunID)
	}
	return receipts, nil
}

// store inserts the event, and its run and job unless the database already
// holds this occurrence for the workflow.
func (s *Service) store(ctx context.Context, tx pgx.Tx, workflowID string, o Occurrence) (Receipt, error) {
	var occurredAt *time.Time
	if !o.OccurredAt.IsZero() {
		occurredAt = &o.OccurredAt
	}

	var eventID string
	err := tx.QueryRow(ctx, `
		INSERT INTO hook_events (workflow_id, external_id, payload, occurred_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (workflow_id, external_id) DO NOTHING
		RETURNING id`, workflowID, o.ExternalID, o.Payload, occurredAt).Scan(&eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{Duplicate: true}, nil
	}
	if err != nil {
		return Receipt{}, fmt.Errorf("insert event: %w", err)
	}

	runID, err := engine.Enqueue(ctx, tx, s.jobs, workflowID, eventID)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{EventID: eventID, RunID: runID}, nil
}

// moveCursor only replaces the value the poll started from, so a slow poller
// cannot send the cursor back.
func moveCursor(ctx context.Context, tx pgx.Tx, workflowID string, move cursorMove) error {
	tag, err := tx.Exec(ctx, `
		INSERT INTO hook_cursors (workflow_id, cursor) VALUES ($1, $2)
		ON CONFLICT (workflow_id) DO UPDATE SET cursor = EXCLUDED.cursor, updated_at = now()
		WHERE hook_cursors.cursor = $3`, workflowID, move.next, move.previous)
	if err != nil {
		return fmt.Errorf("move cursor: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrStaleCursor
	}
	return nil
}

// clean checks the occurrence and makes its payload storable. A poll is one
// transaction: a payload PostgreSQL refuses would be fetched and refused again
// forever, and the cursor would never move.
func (o Occurrence) clean() (Occurrence, error) {
	if strings.TrimSpace(o.ExternalID) == "" {
		return o, fmt.Errorf("%w: empty external identifier", ErrInvalidOccurrence)
	}
	// Not repaired: changing it could merge two different occurrences.
	if !utf8.ValidString(o.ExternalID) || strings.ContainsRune(o.ExternalID, 0) {
		return o, fmt.Errorf("%w: unstorable external identifier", ErrInvalidOccurrence)
	}

	// Decoding replaces invalid UTF-8 and lone surrogates with U+FFFD.
	decoder := json.NewDecoder(bytes.NewReader(o.Payload))
	decoder.UseNumber()
	var object map[string]any
	if !json.Valid(o.Payload) || decoder.Decode(&object) != nil || object == nil {
		return o, fmt.Errorf("%w: payload is not a JSON object", ErrInvalidOccurrence)
	}
	payload, err := json.Marshal(withoutNUL(object))
	if err != nil {
		return o, fmt.Errorf("%w: %w", ErrInvalidOccurrence, err)
	}
	o.Payload = payload
	return o, nil
}

// withoutNUL removes U+0000, which jsonb rejects, from every key and string.
func withoutNUL(value any) any {
	switch v := value.(type) {
	case string:
		return strings.ReplaceAll(v, "\x00", "")
	case []any:
		for i := range v {
			v[i] = withoutNUL(v[i])
		}
	case map[string]any:
		object := make(map[string]any, len(v))
		for key, item := range v {
			object[strings.ReplaceAll(key, "\x00", "")] = withoutNUL(item)
		}
		return object
	}
	return value
}
