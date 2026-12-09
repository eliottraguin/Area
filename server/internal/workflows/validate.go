package workflows

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/eliottraguin/area/server/internal/catalog"
)

const (
	maxNameLength   = 100
	maxNodeIDLength = 50
)

var (
	nodeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

func Validate(def Definition, services []catalog.Service) []Problem {
	v := &validator{services: services}
	v.checkName(def.Name)

	if len(def.Reactions) == 0 && def.Condition == nil {
		v.add(CodeEmptyWorkflow, "", "reactions", "")
	}
	steps := def.steps()
	v.index(def, steps)

	if c := def.Condition; c != nil {
		if len(c.Then) == 0 && len(c.Else) == 0 {
			v.add(CodeEmptyBranches, c.ID, "then", "")
		}
	}
	return v.problems
}

type position struct {
	branch branch
	order  int
	// outputs is nil for the condition, which declares none.
	outputs map[string]catalog.ValueType
}

type validator struct {
	services []catalog.Service
	problems []Problem
	// nodes is every identifier of the definition with its place.
	nodes map[string]position
}

func (v *validator) add(code, nodeID, field, reference string) {
	v.problems = append(v.problems, Problem{Code: code, NodeID: nodeID, Field: field, Reference: reference})
}

func (v *validator) checkName(name string) {
	switch {
	case strings.TrimSpace(name) == "":
		v.add(CodeRequired, "", "name", "")
	case utf8.RuneCountInString(name) > maxNameLength:
		v.add(CodeTooLong, "", "name", "")
	}
}

func (v *validator) index(def Definition, steps []step) {
	v.nodes = map[string]position{}
	record := func(id string, p position) {
		switch {
		case !nodeIDPattern.MatchString(id):
			v.add(CodeInvalidID, id, "id", "")
			return
		case utf8.RuneCountInString(id) > maxNodeIDLength:
			v.add(CodeTooLong, id, "id", "")
			return
		}
		if _, taken := v.nodes[id]; taken {
			v.add(CodeDuplicateID, id, "id", "")
			return
		}
		v.nodes[id] = p
	}
	for i, s := range steps {
		// The condition sits between the main path and the branches.
		order := i
		if s.branch != mainPath {
			order++
		}
		s.order = order
		steps[i] = s
		record(s.ID, position{branch: s.branch, order: order, outputs: v.outputsOf(s)})
	}
	if def.Condition != nil {
		record(def.Condition.ID, position{order: len(def.Reactions) + 1})
	}
}

func (v *validator) outputsOf(s step) map[string]catalog.ValueType {
	if c, ok := v.capability(s); ok {
		return c.Outputs
	}
	return nil
}

func (v *validator) capability(s step) (catalog.Capability, bool) {
	for _, service := range v.services {
		if service.ID != s.Service {
			continue
		}
		declared := service.Reactions
		if s.trigger {
			declared = service.Actions
		}
		for _, c := range declared {
			if c.ID == s.Capability {
				return c, true
			}
		}
	}
	return catalog.Capability{}, false
}
