package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/workflows"
)

var (
	// ErrRunNotFound is returned when the run does not exist or belongs to
	// someone else: the caller cannot tell the two apart.
	ErrRunNotFound = errors.New("run not found")
	// ErrInvalidCursor means the cursor was not returned by List.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// The statuses of a node that has no checkpoint.
const statusPending = "pending"

// RunSummary is what the list of runs shows.
type RunSummary struct {
	ID         string
	WorkflowID string
	Status     string
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
}

// Run is a run with every node, in the order of execution.
type Run struct {
	RunSummary
	// Nodes holds the checkpoints. A node that has none is pending while the
	// run is going on, and skipped once it failed or was cancelled.
	Nodes []Checkpoint
}

// History reads the runs of the users.
type History struct{ pool *pgxpool.Pool }

// NewHistory returns the history of the runs.
func NewHistory(pool *pgxpool.Pool) *History { return &History{pool: pool} }

const summaryColumns = `r.id, r.workflow_id, r.status, r.created_at, r.started_at, r.finished_at`

// scanSummary reads summaryColumns, then the columns that follow them into
// more.
func scanSummary(row pgx.Row, more ...any) (RunSummary, error) {
	var r RunSummary
	err := row.Scan(append([]any{&r.ID, &r.WorkflowID, &r.Status, &r.CreatedAt, &r.StartedAt, &r.FinishedAt}, more...)...)
	return r, err
}

// List returns up to limit runs of a workflow of the user, newest first, and
// the cursor of the next page, empty on the last one. It returns
// workflows.ErrNotFound for the workflow of another user.
func (h *History) List(ctx context.Context, userID, workflowID string, limit int, cursor string) ([]RunSummary, string, error) {
	var before *time.Time
	var beforeID *string
	if cursor != "" {
		createdAt, id, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		before, beforeID = &createdAt, &id
	}

	var owned bool
	if err := h.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM workflows WHERE id = $1 AND user_id = $2)`,
		workflowID, userID).Scan(&owned); err != nil {
		return nil, "", fmt.Errorf("check the owner of the workflow: %w", err)
	}
	if !owned {
		return nil, "", workflows.ErrNotFound
	}

	// One more than asked, to know whether another page follows.
	rows, err := h.pool.Query(ctx, `
		SELECT `+summaryColumns+` FROM runs r
		WHERE r.workflow_id = $1
		  AND ($2::timestamptz IS NULL OR (r.created_at, r.id) < ($2, $3::uuid))
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT $4`, workflowID, before, beforeID, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("list runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (RunSummary, error) { return scanSummary(row) })
	if err != nil {
		return nil, "", fmt.Errorf("list runs: %w", err)
	}
	if len(runs) <= limit {
		return runs, "", nil
	}
	runs = runs[:limit]
	last := runs[limit-1]
	return runs, encodeCursor(last.CreatedAt, last.ID), nil
}

// A cursor marks both sort values of a run, so that runs created at the same
// time are neither skipped nor repeated.
func encodeCursor(createdAt time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(createdAt.UTC().Format(time.RFC3339Nano) + " " + id))
}

func decodeCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	at, id, found := strings.Cut(string(raw), " ")
	createdAt, err := time.Parse(time.RFC3339Nano, at)
	if !found || err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	// uuid reads forms that PostgreSQL refuses, such as urn:uuid:…
	parsed, err := uuid.Parse(id)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	return createdAt, parsed.String(), nil
}

// Get returns a run of the user with its nodes, or ErrRunNotFound.
func (h *History) Get(ctx context.Context, userID, runID string) (Run, error) {
	// One snapshot, so the worker cannot finish the run between the reads.
	tx, err := h.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Run{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var definition, payload []byte
	summary, err := scanSummary(tx.QueryRow(ctx, `
		SELECT `+summaryColumns+`, r.definition, e.payload
		FROM runs r
		JOIN workflows w ON w.id = r.workflow_id
		JOIN hook_events e ON e.id = r.event_id
		WHERE r.id = $1 AND w.user_id = $2`, runID, userID), &definition, &payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrRunNotFound
	}
	if err != nil {
		return Run{}, fmt.Errorf("read run: %w", err)
	}
	checkpoints, err := readCheckpoints(ctx, tx, runID)
	if err != nil {
		return Run{}, err
	}
	run := Run{RunSummary: summary, Nodes: checkpoints}
	// A run of an earlier release that never started has no definition.
	if definition == nil {
		return run, nil
	}
	var def workflows.Definition
	if err := decode(definition, &def); err != nil {
		return Run{}, fmt.Errorf("decode the definition: %w", err)
	}
	var event map[string]any
	if err := decode(payload, &event); err != nil {
		return Run{}, fmt.Errorf("decode event: %w", err)
	}
	// The outputs of the trigger are the event, which its checkpoint does not
	// copy.
	for i := range checkpoints {
		if checkpoints[i].NodeID == def.Trigger.ID {
			checkpoints[i].Output = triggerOutput(event)
		}
	}
	run.Nodes = withUnreached(checkpoints, def, summary.Status)
	return run, nil
}

// withUnreached adds the nodes of the definition that have no checkpoint.
func withUnreached(checkpoints []Checkpoint, def workflows.Definition, runStatus string) []Checkpoint {
	status := StatusSkipped
	if runStatus == "queued" || runStatus == "running" {
		status = statusPending
	}
	recorded := map[string]bool{}
	for _, cp := range checkpoints {
		recorded[cp.NodeID] = true
	}
	// The ids in the order of execution: the condition sits between the main
	// path and its branches.
	var ids []string
	for _, n := range def.Nodes() {
		ids = append(ids, n.ID)
	}
	if c := def.Condition; c != nil {
		ids = slices.Insert(ids, 1+len(def.Reactions), c.ID)
	}
	out := slices.Clone(checkpoints)
	for position, id := range ids {
		if !recorded[id] {
			out = append(out, Checkpoint{NodeID: id, Position: position, Status: status})
		}
	}
	slices.SortStableFunc(out, func(a, b Checkpoint) int { return a.Position - b.Position })
	return out
}
