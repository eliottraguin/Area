package workflows

import (
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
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
	for _, s := range steps {
		v.checkNode(s)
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

func (v *validator) checkNode(s step) {
	var service *catalog.Service
	for i := range v.services {
		if v.services[i].ID == s.Service {
			service = &v.services[i]
		}
	}
	if service == nil {
		v.add(CodeUnknownService, s.ID, "service_id", "")
		return
	}
	c, ok := v.capability(s)
	if !ok {
		code := CodeUnknownCapability
		// The capability may exist, on the other side of the service.
		other := service.Actions
		if s.trigger {
			other = service.Reactions
		}
		if slices.ContainsFunc(other, func(o catalog.Capability) bool { return o.ID == s.Capability }) {
			code = CodeWrongCapabilityKind
		}
		v.add(code, s.ID, "capability_id", "")
		return
	}
	v.checkParameters(s, c)
}

func (v *validator) checkParameters(s step, c catalog.Capability) {
	declared := map[string]catalog.Parameter{}
	for _, p := range c.Parameters {
		declared[p.Name] = p
		value, present := s.Parameters[p.Name]
		if blankValue(value, present) {
			if p.Required {
				v.add(CodeRequired, s.ID, p.Name, "")
			}
			continue
		}
		v.checkValue(s, p, value)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Parameters)) {
		if _, ok := declared[name]; !ok {
			v.add(CodeUnknownParameter, s.ID, name, "")
		}
	}
}

func blankValue(value any, present bool) bool {
	if !present || value == nil {
		return true
	}
	text, isText := value.(string)
	return isText && strings.TrimSpace(text) == ""
}

// checkValue checks the type of a parameter.
func (v *validator) checkValue(s step, p catalog.Parameter, value any) {
	text, isText := value.(string)
	if p.Type == catalog.String {
		if !isText {
			v.add(CodeInvalidType, s.ID, p.Name, "")
		}
		return
	}
	if isText || !holds(p.Type, value) {
		v.add(CodeInvalidType, s.ID, p.Name, "")
	}
	_ = text
}

func holds(t catalog.ValueType, value any) bool {
	switch t {
	case catalog.Boolean:
		_, ok := value.(bool)
		return ok
	case catalog.Integer:
		n, ok := number(value)
		return ok && n == math.Trunc(n)
	case catalog.Number:
		_, ok := number(value)
		return ok
	}
	return false
}

func number(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}
