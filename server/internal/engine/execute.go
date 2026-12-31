package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// The statuses of a checkpoint.
const (
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusSkipped   = "skipped"
)

// checkpointTimeout bounds the write that records a finished node.
const checkpointTimeout = 5 * time.Second

// reactionTimeout bounds one call to a connector.
const reactionTimeout = 30 * time.Second

// Checkpoint is the record of a node that finished, or was skipped.
type Checkpoint struct {
	NodeID   string
	Position int
	Status   string
	// Branch is "then" or "else", for a condition only.
	Branch   string
	Output   map[string]any
	Error    *NodeError
	Attempts int
	// StartedAt is zero for a skipped node.
	StartedAt   time.Time
	CompletedAt time.Time
}

// Store keeps the checkpoints of the runs.
type Store interface {
	// Checkpoints returns those of a run, by node.
	Checkpoints(ctx context.Context, runID string) (map[string]Checkpoint, error)
	// Save writes all the checkpoints or none. It replaces a failed one and
	// never a succeeded one.
	Save(ctx context.Context, runID string, checkpoints ...Checkpoint) error
}

// Execution is a run to carry out.
type Execution struct {
	RunID  string
	UserID string
	// Event is what the trigger received: its outputs.
	Event      map[string]any
	Definition workflows.Definition
}

// Engine interprets definitions, one node at a time.
type Engine struct {
	Services  []catalog.Service
	Connector Connector
	Triggers  map[string]func(context.Context, string) error
	Store     Store
	// Logger records why a connector failed, nowhere when nil.
	Logger *slog.Logger
	// Now is the clock of the checkpoints, time.Now when nil.
	Now func() time.Time
}

// Execute runs the trigger, the reactions in order, the condition, then the
// reactions of the branch it chooses. Each node is recorded before the next
// one starts, and a node that already succeeded is not run again, so calling
// Execute again resumes the run.
//
// It stops at the first node that fails and returns an error wrapping its
// *NodeError. Any other error comes from the store.
func (e Engine) Execute(ctx context.Context, x Execution) error {
	done, err := e.Store.Checkpoints(ctx, x.RunID)
	if err != nil {
		return fmt.Errorf("read checkpoints: %w", err)
	}
	r := &run{Engine: e, Execution: x, done: done, outputs: map[string]map[string]any{}}
	def := x.Definition

	if err := r.trigger(ctx); err != nil {
		return err
	}
	position := 1
	for _, node := range def.Reactions {
		if err := r.reaction(ctx, node, position); err != nil {
			return err
		}
		position++
	}
	c := def.Condition
	if c == nil {
		return nil
	}
	chosen, err := r.condition(ctx, *c, position)
	if err != nil {
		return err
	}
	branch, position := c.Then, position+1
	if chosen == "else" {
		branch, position = c.Else, position+len(c.Then)
	}
	for _, node := range branch {
		if err := r.reaction(ctx, node, position); err != nil {
			return err
		}
		position++
	}
	return nil
}

// run is the state of one call to Execute.
type run struct {
	Engine
	Execution
	done map[string]Checkpoint
	// outputs holds what the nodes that succeeded produced.
	outputs map[string]map[string]any
}

func (r *run) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// trigger records that the run received its event. The checkpoint has no
// output: the event is already stored, and personal data is not copied.
func (r *run) trigger(ctx context.Context) error {
	id := r.Definition.Trigger.ID
	r.outputs[id] = triggerOutput(r.Event)
	if r.done[id].Status == StatusSucceeded {
		return nil
	}
	cp := Checkpoint{NodeID: id, Attempts: r.done[id].Attempts + 1, StartedAt: r.now()}
	if r.Event["_area_trigger_error"] == "invalid_message_encoding" {
		cp.CompletedAt = r.now()
		return r.fail(ctx, cp, &NodeError{Code: "invalid_message_encoding", Message: "The message text encoding could not be decoded", Permanent: true})
	}
	if check := r.Triggers[r.Definition.Trigger.Service]; check != nil {
		checkCtx, cancel := context.WithTimeout(ctx, reactionTimeout)
		err := check(checkCtx, r.UserID)
		cancel()
		if err != nil {
			cp.CompletedAt = r.now()
			return r.fail(ctx, cp, nodeError(err))
		}
	}
	cp.Status, cp.CompletedAt = StatusSucceeded, r.now()
	return r.save(ctx, cp)
}

func (r *run) reaction(ctx context.Context, node workflows.Node, position int) error {
	previous := r.done[node.ID]
	if previous.Status == StatusSucceeded {
		r.outputs[node.ID] = previous.Output
		return nil
	}
	cp := Checkpoint{NodeID: node.ID, Position: position, Attempts: previous.Attempts + 1, StartedAt: r.now()}

	var output map[string]any
	parameters, failure := r.parameters(node)
	if failure == nil {
		var trace string
		if node.Service == r.Definition.Trigger.Service {
			trace, _ = r.Event[TriggerTraceKey].(string)
		}
		var err error
		output, err = r.react(ctx, Reaction{
			UserID: r.UserID, Service: node.Service, Capability: node.Capability,
			TriggerTrace:   trace,
			Parameters:     parameters,
			IdempotencyKey: r.RunID + ":" + node.ID,
		})
		if err != nil {
			failure = nodeError(err)
			r.logFailure(ctx, node, err)
		}
	}
	cp.CompletedAt = r.now()
	if failure != nil {
		return r.fail(ctx, cp, failure)
	}
	cp.Status, cp.Output = StatusSucceeded, storable(output)
	if err := r.save(ctx, cp); err != nil {
		return err
	}
	// Read back, because the database rewrites some numbers (1e3 becomes
	// 1000): the next nodes must get the same text as on a resumed run.
	saved, err := r.Store.Checkpoints(ctx, r.RunID)
	if err != nil {
		return fmt.Errorf("read checkpoint of node %s: %w", node.ID, err)
	}
	r.outputs[node.ID] = saved[node.ID].Output
	return nil
}

func (r *run) react(ctx context.Context, reaction Reaction) (map[string]any, error) {
	limit := reactionTimeout
	if connectors, ok := r.Connector.(Connectors); ok {
		limit = connectors.timeout(reaction.Service)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return r.Connector.React(ctx, reaction)
}

// logFailure leaves a trace of an error that the history does not keep. Its
// text could hold a secret, so only its types are logged. A *NodeError is not
// logged here: it is recorded with the run.
func (r *run) logFailure(ctx context.Context, node workflows.Node, err error) {
	var known *NodeError
	if r.Logger == nil || errors.As(err, &known) {
		return
	}
	cause := err
	for next := errors.Unwrap(cause); next != nil; next = errors.Unwrap(cause) {
		cause = next
	}
	r.Logger.WarnContext(ctx, "reaction failed",
		"run_id", r.RunID, "node_id", node.ID, "service", node.Service, "capability", node.Capability,
		"error_type", fmt.Sprintf("%T", err), "cause_type", fmt.Sprintf("%T", cause),
		"timed_out", errors.Is(err, context.DeadlineExceeded))
}

// condition returns the branch taken. The nodes of the other one are recorded
// as skipped with the condition, so that history lists every node.
func (r *run) condition(ctx context.Context, c workflows.Condition, position int) (string, error) {
	previous := r.done[c.ID]
	if previous.Status == StatusSucceeded {
		return previous.Branch, nil
	}
	cp := Checkpoint{NodeID: c.ID, Position: position, Attempts: previous.Attempts + 1, StartedAt: r.now()}

	left, failure := r.expand("left", c.Left)
	var right string
	if failure == nil {
		right, failure = r.expand("right", c.Right)
	}
	var result bool
	if failure == nil {
		result, failure = evaluate(c.Operator, left, right)
	}
	cp.CompletedAt = r.now()
	if failure != nil {
		return "", r.fail(ctx, cp, failure)
	}

	cp.Status, cp.Branch = StatusSucceeded, "then"
	skipped, first := c.Else, position+1+len(c.Then)
	if !result {
		cp.Branch = "else"
		skipped, first = c.Then, position+1
	}
	cp.Output = map[string]any{"branch": cp.Branch}
	checkpoints := []Checkpoint{cp}
	for i, node := range skipped {
		checkpoints = append(checkpoints, Checkpoint{
			NodeID: node.ID, Position: first + i, Status: StatusSkipped, CompletedAt: cp.CompletedAt,
		})
	}
	if err := r.save(ctx, checkpoints...); err != nil {
		return "", err
	}
	return cp.Branch, nil
}

func (r *run) fail(ctx context.Context, cp Checkpoint, failure *NodeError) error {
	cp.Status, cp.Error = StatusFailed, failure
	if err := r.save(ctx, cp); err != nil {
		return err
	}
	return fmt.Errorf("node %s: %w", cp.NodeID, failure)
}

// save outlives a cancelled job: once an effect happened, losing its record
// would make the next attempt perform it again.
func (r *run) save(ctx context.Context, checkpoints ...Checkpoint) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
	defer cancel()
	if err := r.Store.Save(ctx, r.RunID, checkpoints...); err != nil {
		return fmt.Errorf("save checkpoint of node %s: %w", checkpoints[0].NodeID, err)
	}
	return nil
}

// parameters replaces the references of a node. A text parameter gets a text.
// Another one made of a single reference gets the value with its type.
func (r *run) parameters(node workflows.Node) (map[string]any, *NodeError) {
	types := r.parameterTypes(node)
	out := make(map[string]any, len(node.Parameters))
	// Sorted, so that the same missing value is reported on every attempt.
	for _, name := range slices.Sorted(maps.Keys(node.Parameters)) {
		text, isText := node.Parameters[name].(string)
		if !isText {
			out[name] = node.Parameters[name]
			continue
		}
		if t, declared := types[name]; declared && t != catalog.String {
			if source, key, ok := workflows.Reference(text); ok {
				value, found := r.value(source, key)
				if !found {
					return nil, missingValue(name, text)
				}
				out[name] = value
				continue
			}
		}
		expanded, failure := r.expand(name, text)
		if failure != nil {
			return nil, failure
		}
		out[name] = expanded
	}
	return out, nil
}

func (r *run) parameterTypes(node workflows.Node) map[string]catalog.ValueType {
	types := map[string]catalog.ValueType{}
	for _, service := range r.Services {
		if service.ID != node.Service {
			continue
		}
		for _, c := range service.Reactions {
			if c.ID != node.Capability {
				continue
			}
			for _, p := range c.Parameters {
				types[p.Name] = p.Type
			}
		}
	}
	return types
}

// value reads an output. A null one counts as missing.
func (r *run) value(node, key string) (any, bool) {
	value := r.outputs[node][key]
	return value, value != nil
}

func (r *run) expand(field, text string) (string, *NodeError) {
	expanded, missing := workflows.Expand(text, func(node, key string) (string, bool) {
		value, ok := r.value(node, key)
		if !ok {
			return "", false
		}
		return asText(value), true
	})
	if missing != "" {
		return "", missingValue(field, missing)
	}
	return expanded, nil
}

func missingValue(field, reference string) *NodeError {
	return &NodeError{
		Code:      CodeMissingValue,
		Message:   fmt.Sprintf("The field %s needs %s, which has no value", field, reference),
		Permanent: true,
	}
}

func nodeError(err error) *NodeError {
	var failure *NodeError
	if errors.As(err, &failure) {
		return failure
	}
	return &NodeError{Code: CodeReactionFailed, Message: "The reaction failed"}
}

func asText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// Only the matching connector receives its internal trace. Keep it out of
// both public run history and the values available to workflow templates.
func triggerOutput(event map[string]any) map[string]any {
	output := storable(event)
	delete(output, TriggerTraceKey)
	return output
}

// storable returns the output as plain JSON values, the form the database
// holds. U+0000 is removed: jsonb refuses it, and the checkpoint of a
// performed effect must be written.
func storable(output map[string]any) map[string]any {
	clean := map[string]any{}
	encoded, err := json.Marshal(output)
	if err != nil {
		return clean
	}
	var decoded map[string]any
	if decode(encoded, &decoded) != nil {
		return clean
	}
	for key, value := range decoded {
		clean[strings.ReplaceAll(key, "\x00", "")] = withoutNUL(value)
	}
	return clean
}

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
