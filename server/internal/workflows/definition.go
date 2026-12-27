package workflows

// Definition is a workflow as the builder submits it: one trigger, the
// reactions that follow it in order, then at most one condition whose two
// branches only hold reactions.
//
// The shape is the whole graph. A cycle, a nested condition, a merge or a
// dangling edge cannot be written in it, so they cannot reach the database:
// the edges are derived from the shape when the definition is saved.
//
// A branch may be empty and ends the run successfully; the two branches of a
// condition are never both empty, and a definition has a reaction or a
// condition. There is no maximum number of reactions.
//
// Each run keeps its definition as JSON: renaming a tag loses that field of the
// runs already saved.
type Definition struct {
	Name      string     `json:"name"`
	Trigger   Node       `json:"trigger"`
	Reactions []Node     `json:"reactions"`
	Condition *Condition `json:"condition,omitempty"`
}

// Node is the trigger or a reaction.
type Node struct {
	ID         string         `json:"id"`
	Service    string         `json:"service"`
	Capability string         `json:"capability"`
	Parameters map[string]any `json:"parameters"`
}

// Condition compares two texts and runs one of two branches.
type Condition struct {
	ID       string `json:"id"`
	Left     string `json:"left"`
	Operator string `json:"operator"`
	Right    string `json:"right"`
	Then     []Node `json:"then"`
	Else     []Node `json:"else"`
}

// Problem is a reason to refuse a definition. Code is a stable identifier that
// the clients translate; Field names the rejected property of the node
// NodeID, or of the workflow when NodeID is empty.
type Problem struct {
	Code      string
	NodeID    string
	Field     string
	Reference string
}

// The codes of Problem.
const (
	CodeRequired            = "required"
	CodeTooLong             = "too_long"
	CodeInvalidID           = "invalid_id"
	CodeInvalidCharacter    = "invalid_character"
	CodeDuplicateID         = "duplicate_id"
	CodeEmptyWorkflow       = "empty_workflow"
	CodeEmptyBranches       = "empty_branches"
	CodeUnknownService      = "unknown_service"
	CodeUnknownCapability   = "unknown_capability"
	CodeWrongCapabilityKind = "wrong_capability_kind"
	CodeUnknownParameter    = "unknown_parameter"
	CodeInvalidType         = "invalid_type"
	CodeInvalidFormat       = "invalid_format"
	CodeInvalidOperator     = "invalid_operator"
	CodeInvalidReference    = "invalid_reference"
	CodeUnknownReference    = "unknown_reference"
	CodeForwardReference    = "forward_reference"
	CodeUnreachableOutput   = "unreachable_output"
	CodeNotSubscribed       = "not_subscribed"
	CodeTriggerUnavailable  = "trigger_unavailable"
)

// branch says where a node sits.
type branch string

const (
	mainPath   branch = ""
	thenBranch branch = "then"
	elseBranch branch = "else"
)

// step is a node with its place in the definition.
type step struct {
	Node
	trigger bool
	branch  branch
	// order is the position in execution order: the trigger, the reactions,
	// the condition, then the nodes of the branches.
	order int
}

// steps lists the nodes in execution order. The condition is not one of them:
// it has no capability, only an identifier and an order.
func (d Definition) steps() []step {
	out := []step{{Node: d.Trigger, trigger: true}}
	for _, n := range d.Reactions {
		out = append(out, step{Node: n})
	}
	if d.Condition != nil {
		for _, n := range d.Condition.Then {
			out = append(out, step{Node: n, branch: thenBranch})
		}
		for _, n := range d.Condition.Else {
			out = append(out, step{Node: n, branch: elseBranch})
		}
	}
	return out
}

// Nodes lists the trigger and every reaction, in execution order.
func (d Definition) Nodes() []Node {
	steps := d.steps()
	nodes := make([]Node, len(steps))
	for i, s := range steps {
		nodes[i] = s.Node
	}
	return nodes
}
