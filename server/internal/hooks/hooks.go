// Package hooks accepts the occurrences detected by polling or webhooks and
// turns each of them into one workflow run.
//
// The caller is trusted: a webhook handler verifies the provider's signature
// before calling Accept. A nil error means the transaction committed, so the
// caller may then acknowledge the delivery; on any error nothing was stored
// and the occurrence must be delivered or polled again.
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
)

// Occurrence is one event of a provider, as seen by one workflow.
type Occurrence struct {
	// ExternalID is the provider's identifier of the occurrence. It must be
	// the same on every delivery: it is what deduplicates them.
	ExternalID string
	// Payload is the JSON object the workflow's templates read.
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
	receipts, err := s.accept(ctx, workflowID, []Occurrence{o})
	if err != nil {
		return Receipt{}, err
	}
	return receipts[0], nil
}

func (s *Service) accept(ctx context.Context, workflowID string, occurrences []Occurrence) ([]Receipt, error) {
	for _, o := range occurrences {
		if err := o.validate(); err != nil {
			return nil, err
		}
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

	receipts := make([]Receipt, 0, len(occurrences))
	for _, o := range occurrences {
		receipt, err := s.store(ctx, tx, workflowID, o)
		if err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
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

func (o Occurrence) validate() error {
	if strings.TrimSpace(o.ExternalID) == "" {
		return fmt.Errorf("%w: empty external identifier", ErrInvalidOccurrence)
	}
	if !json.Valid(o.Payload) || !bytes.HasPrefix(bytes.TrimSpace(o.Payload), []byte("{")) {
		return fmt.Errorf("%w: payload is not a JSON object", ErrInvalidOccurrence)
	}
	return nil
}
