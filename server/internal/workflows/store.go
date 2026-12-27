package workflows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/catalog"
)

// ErrNotFound is returned when the workflow does not exist or belongs to
// someone else: the caller cannot tell the two apart.
var ErrNotFound = errors.New("workflow not found")

// Workflow is a saved definition.
type Workflow struct {
	ID      string
	Enabled bool
	Definition
}

// Summary is what a list shows.
type Summary struct {
	ID      string
	Name    string
	Enabled bool
	Trigger Node
}

// Store saves the workflows of the users.
type Store struct {
	pool     *pgxpool.Pool
	services []catalog.Service
	pollers  map[string]bool
}

// WithPollers configures which trigger capabilities this API can activate.
func (s *Store) WithPollers(pollers map[string]bool) {
	s.pollers = pollers
}

func PollerKey(service, capability string) string { return service + "\x00" + capability }

// NewStore returns the store of the workflows, checked against the catalogue.
func NewStore(pool *pgxpool.Pool, services []catalog.Service) *Store {
	return &Store{pool: pool, services: services}
}

// Create saves a new, disabled workflow for the user. When the definition is
// refused, it returns the problems and saves nothing.
func (s *Store) Create(ctx context.Context, userID string, def Definition) (Workflow, []Problem, error) {
	var saved Workflow
	problems, err := s.inTx(ctx, func(tx pgx.Tx) ([]Problem, error) {
		problems, err := s.check(ctx, tx, userID, def)
		if err != nil || len(problems) > 0 {
			return problems, err
		}
		saved = Workflow{Definition: def}
		if err := tx.QueryRow(ctx,
			`INSERT INTO workflows (user_id, name) VALUES ($1, $2) RETURNING id`,
			userID, def.Name).Scan(&saved.ID); err != nil {
			return nil, fmt.Errorf("insert workflow: %w", err)
		}
		return nil, writeGraph(ctx, tx, saved.ID, def)
	})
	return saved, problems, err
}

// Replace swaps the name and the steps of a workflow of the user and keeps
// its enabled state. When the definition is refused, the workflow stays as it
// was. It returns ErrNotFound for the workflow of another user.
func (s *Store) Replace(ctx context.Context, userID, id string, def Definition) (Workflow, []Problem, error) {
	var saved Workflow
	problems, err := s.inTx(ctx, func(tx pgx.Tx) ([]Problem, error) {
		// The lock serializes two edits of the same workflow.
		var enabled bool
		err := tx.QueryRow(ctx,
			`SELECT enabled FROM workflows WHERE id = $1 AND user_id = $2 FOR UPDATE`,
			id, userID).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("lock workflow: %w", err)
		}
		problems, err := s.check(ctx, tx, userID, def)
		if err != nil || len(problems) > 0 {
			return problems, err
		}
		// A new source must not inherit another channel's cursor or import
		// messages from before the edit. Preserve progress on reaction edits.
		trigger := def.Trigger
		if enabled {
			if problems := s.checkTrigger(trigger); len(problems) > 0 {
				return problems, nil
			}
		}
		if trigger.Parameters == nil {
			trigger.Parameters = map[string]any{}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE workflows SET name=$2, updated_at=clock_timestamp(),
				enabled_since=CASE WHEN enabled AND NOT EXISTS (
					SELECT FROM nodes WHERE workflow_id=$1 AND kind='trigger'
						AND service=$3 AND type=$4 AND params=$5
				) THEN clock_timestamp() ELSE enabled_since END
			WHERE id=$1`, id, def.Name, trigger.Service, trigger.Capability, trigger.Parameters); err != nil {
			return nil, fmt.Errorf("update workflow: %w", err)
		}
		// Deleting the nodes deletes their edges.
		if _, err := tx.Exec(ctx, `DELETE FROM nodes WHERE workflow_id = $1`, id); err != nil {
			return nil, fmt.Errorf("delete nodes: %w", err)
		}
		saved = Workflow{ID: id, Enabled: enabled, Definition: def}
		return nil, writeGraph(ctx, tx, id, def)
	})
	return saved, problems, err
}

// inTx runs fn in a transaction that commits only when fn finds no problem.
func (s *Store) inTx(ctx context.Context, fn func(pgx.Tx) ([]Problem, error)) ([]Problem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	problems, err := fn(tx)
	if err != nil || len(problems) > 0 {
		return problems, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return nil, nil
}

// check validates the definition, then the subscriptions of the user, so that
// the builder gets every problem at once.
func (s *Store) check(ctx context.Context, tx pgx.Tx, userID string, def Definition) ([]Problem, error) {
	problems := Validate(def, s.services)

	rows, err := tx.Query(ctx, `SELECT c.service FROM connections c LEFT JOIN shared_oauth_grants g ON g.id=c.shared_grant_id
		WHERE c.user_id = $1 AND NOT c.reconnect_required AND (g.id IS NULL OR NOT g.reconnect_required) FOR SHARE OF c`, userID)
	if err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}
	subscribed := map[string]bool{}
	for rows.Next() {
		var service string
		if err := rows.Scan(&service); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan subscription: %w", err)
		}
		subscribed[service] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}
	// A service the catalogue does not know is already a problem.
	known := map[string]bool{}
	for _, service := range s.services {
		known[service.ID] = true
	}
	for _, n := range def.Nodes() {
		if known[n.Service] && !subscribed[n.Service] {
			problems = append(problems, Problem{Code: CodeNotSubscribed, NodeID: n.ID, Field: "service_id"})
		}
	}
	return problems, nil
}

// writeGraph stores the nodes and derives the edges from the shape of the
// definition: the trigger, the reactions in order, then the condition, whose
// 'true' and 'false' edges lead to the first node of each branch.
func writeGraph(ctx context.Context, tx pgx.Tx, workflowID string, def Definition) error {
	insert := func(kind string, key string, service *string, typ string, params map[string]any) (string, error) {
		if params == nil {
			params = map[string]any{}
		}
		encoded, err := json.Marshal(params)
		if err != nil {
			return "", fmt.Errorf("encode parameters of %s: %w", key, err)
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO nodes (workflow_id, key, kind, service, type, params)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			workflowID, key, kind, service, typ, encoded).Scan(&id)
		if err != nil {
			return "", fmt.Errorf("insert node %s: %w", key, err)
		}
		return id, nil
	}
	link := func(from, to string, branch *string) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO edges (workflow_id, from_node_id, to_node_id, branch)
			VALUES ($1, $2, $3, $4)`, workflowID, from, to, branch); err != nil {
			return fmt.Errorf("insert edge: %w", err)
		}
		return nil
	}
	// chain inserts nodes one after the other and returns the first and last.
	chain := func(kind string, nodes []Node) (first, last string, err error) {
		for _, n := range nodes {
			service := n.Service
			id, err := insert(kind, n.ID, &service, n.Capability, n.Parameters)
			if err != nil {
				return "", "", err
			}
			if last != "" {
				if err := link(last, id, nil); err != nil {
					return "", "", err
				}
			}
			if first == "" {
				first = id
			}
			last = id
		}
		return first, last, nil
	}

	service := def.Trigger.Service
	triggerID, err := insert("trigger", def.Trigger.ID, &service, def.Trigger.Capability, def.Trigger.Parameters)
	if err != nil {
		return err
	}
	first, last, err := chain("reaction", def.Reactions)
	if err != nil {
		return err
	}
	tail := triggerID
	if first != "" {
		if err := link(triggerID, first, nil); err != nil {
			return err
		}
		tail = last
	}
	c := def.Condition
	if c == nil {
		return nil
	}
	conditionID, err := insert("condition", c.ID, nil, c.Operator, map[string]any{"left": c.Left, "right": c.Right})
	if err != nil {
		return err
	}
	if err := link(tail, conditionID, nil); err != nil {
		return err
	}
	for _, b := range []struct {
		name  string
		nodes []Node
	}{{"true", c.Then}, {"false", c.Else}} {
		first, _, err := chain("reaction", b.nodes)
		if err != nil {
			return err
		}
		if first != "" {
			if err := link(conditionID, first, &b.name); err != nil {
				return err
			}
		}
	}
	return nil
}

// Get returns a workflow of the user, or ErrNotFound.
func (s *Store) Get(ctx context.Context, userID, id string) (Workflow, error) {
	// One snapshot, so an edit cannot slip between the reads.
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Workflow{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	w := Workflow{ID: id}
	err = tx.QueryRow(ctx,
		`SELECT name, enabled FROM workflows WHERE id = $1 AND user_id = $2`,
		id, userID).Scan(&w.Name, &w.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workflow{}, ErrNotFound
	}
	if err != nil {
		return Workflow{}, fmt.Errorf("read workflow: %w", err)
	}
	if err := readGraph(ctx, tx, &w); err != nil {
		return Workflow{}, err
	}
	return w, nil
}

// readGraph fills the steps of w from its nodes and edges.
func readGraph(ctx context.Context, tx pgx.Tx, w *Workflow) error {
	id := w.ID

	type stored struct {
		Node
		kind string
	}
	nodes := map[string]*stored{}
	rows, err := tx.Query(ctx,
		`SELECT id, key, kind, COALESCE(service, ''), type, params FROM nodes WHERE workflow_id = $1`, id)
	if err != nil {
		return fmt.Errorf("read nodes: %w", err)
	}
	for rows.Next() {
		var nodeID string
		var n stored
		var params []byte
		if err := rows.Scan(&nodeID, &n.ID, &n.kind, &n.Service, &n.Capability, &params); err != nil {
			rows.Close()
			return fmt.Errorf("scan node: %w", err)
		}
		// Numbers stay as written: a float64 would round large identifiers.
		decoder := json.NewDecoder(bytes.NewReader(params))
		decoder.UseNumber()
		if err := decoder.Decode(&n.Parameters); err != nil {
			rows.Close()
			return fmt.Errorf("decode parameters of %s: %w", n.ID, err)
		}
		nodes[nodeID] = &n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read nodes: %w", err)
	}

	type edge struct{ to, branch string }
	next := map[string][]edge{}
	rows, err = tx.Query(ctx,
		`SELECT from_node_id, to_node_id, COALESCE(branch, '') FROM edges WHERE workflow_id = $1`, id)
	if err != nil {
		return fmt.Errorf("read edges: %w", err)
	}
	for rows.Next() {
		var from string
		var e edge
		if err := rows.Scan(&from, &e.to, &e.branch); err != nil {
			rows.Close()
			return fmt.Errorf("scan edge: %w", err)
		}
		next[from] = append(next[from], e)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read edges: %w", err)
	}

	// walk follows the edges of one branch ('' for the main path) from node
	// from, and stops at a condition. Each node has at most one successor per
	// branch, and the graph is acyclic by construction.
	var triggerID string
	for nodeID, n := range nodes {
		if n.kind == "trigger" {
			triggerID = nodeID
		}
	}
	if triggerID == "" {
		return fmt.Errorf("workflow %s has no trigger", id)
	}
	w.Trigger = nodes[triggerID].Node
	w.Reactions = []Node{}
	walk := func(from, branch string, into *[]Node) (conditionID string, err error) {
		for steps := 0; steps <= len(nodes); steps++ {
			var successor *edge
			for _, e := range next[from] {
				if e.branch == branch {
					successor = &e
					break
				}
			}
			if successor == nil {
				return "", nil
			}
			n := nodes[successor.to]
			if n.kind == "condition" {
				return successor.to, nil
			}
			*into = append(*into, n.Node)
			from, branch = successor.to, ""
		}
		return "", fmt.Errorf("workflow %s has a cycle", id)
	}
	conditionID, err := walk(triggerID, "", &w.Reactions)
	if err != nil {
		return err
	}
	if conditionID != "" {
		n := nodes[conditionID]
		w.Condition = &Condition{ID: n.ID, Operator: n.Capability, Then: []Node{}, Else: []Node{}}
		w.Condition.Left, _ = n.Parameters["left"].(string)
		w.Condition.Right, _ = n.Parameters["right"].(string)
		if _, err := walk(conditionID, "true", &w.Condition.Then); err != nil {
			return err
		}
		if _, err := walk(conditionID, "false", &w.Condition.Else); err != nil {
			return err
		}
	}
	return nil
}

// List returns the workflows of the user, newest first.
func (s *Store) List(ctx context.Context, userID string) ([]Summary, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT w.id, w.name, w.enabled, COALESCE(n.service,''), COALESCE(n.type,'')
		 FROM workflows w LEFT JOIN nodes n ON n.workflow_id=w.id AND n.kind='trigger'
		 WHERE w.user_id = $1 ORDER BY w.id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list workflows: %w", err)
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		var w Summary
		if err := rows.Scan(&w.ID, &w.Name, &w.Enabled, &w.Trigger.Service, &w.Trigger.Capability); err != nil {
			return nil, fmt.Errorf("scan workflow: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
