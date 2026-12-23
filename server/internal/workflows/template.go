package workflows

import (
	"maps"
	"slices"
)

// A template is a definition that another user can save as their own. It
// leaves out the values that name something of the owner's account, and lists
// them as slots for the recipient to fill.

// The codes of Problem that only an import answers.
const (
	CodeInvalidTemplate    = "invalid_template"
	CodeUnsupportedVersion = "unsupported_version"
	CodeChecksumMismatch   = "checksum_mismatch"
)

// Slot is a parameter that a template leaves out.
type Slot struct {
	NodeID string
	Name   string
}

// Services lists the services that the nodes of d use, sorted.
func (d Definition) Services() []string {
	out := []string{}
	for _, n := range d.Nodes() {
		out = append(out, n.Service)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Detach returns a copy of def without its account-bound values, and the
// slots they leave. A value that is one reference to an earlier output names
// nothing of the account and stays.
func (s *Store) Detach(def Definition) (Definition, []Slot) {
	out := def.clone()
	slots := []Slot{}
	out.eachNode(func(n *Node, trigger bool) {
		for _, p := range s.parameters(*n, trigger) {
			value, present := n.Parameters[p]
			if !present {
				continue
			}
			if text, ok := value.(string); ok {
				if _, _, reference := Reference(text); reference {
					continue
				}
			}
			delete(n.Parameters, p)
			slots = append(slots, Slot{NodeID: n.ID, Name: p})
		}
	})
	return out, slots
}

// parameters names the account-bound parameters of the capability of n.
func (s *Store) parameters(n Node, trigger bool) []string {
	v := &validator{services: s.services}
	c, ok := v.capability(step{Node: n, trigger: trigger})
	if !ok {
		return nil
	}
	var out []string
	for _, p := range c.Parameters {
		if p.AccountBound {
			out = append(out, p.Name)
		}
	}
	return out
}

// clone copies what eachNode lets a caller change.
func (d Definition) clone() Definition {
	nodes := func(in []Node) []Node {
		out := slices.Clone(in)
		for i := range out {
			out[i].Parameters = maps.Clone(out[i].Parameters)
			if out[i].Parameters == nil {
				out[i].Parameters = map[string]any{}
			}
		}
		return out
	}
	d.Trigger = nodes([]Node{d.Trigger})[0]
	d.Reactions = nodes(d.Reactions)
	if d.Condition != nil {
		c := *d.Condition
		c.Then, c.Else = nodes(c.Then), nodes(c.Else)
		d.Condition = &c
	}
	return d
}

// eachNode visits the trigger, then every reaction, in execution order.
func (d *Definition) eachNode(visit func(n *Node, trigger bool)) {
	visit(&d.Trigger, true)
	for i := range d.Reactions {
		visit(&d.Reactions[i], false)
	}
	if d.Condition != nil {
		for i := range d.Condition.Then {
			visit(&d.Condition.Then[i], false)
		}
		for i := range d.Condition.Else {
			visit(&d.Condition.Else[i], false)
		}
	}
}
