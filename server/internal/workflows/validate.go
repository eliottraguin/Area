package workflows

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/numeric"
)

const (
	maxNameLength   = 100
	maxNodeIDLength = 50
	// maxReferenceEcho bounds the text of a malformed template sent back.
	maxReferenceEcho = 100
)

var (
	nodeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	// template finds {{ node.key }}; the inner text is checked separately so
	// that a malformed reference is reported instead of ignored.
	template     = regexp.MustCompile(`\{\{(.*?)\}\}`)
	referencePat = regexp.MustCompile(`^([a-z][a-z0-9_]*)\.([a-z][a-z0-9_]*)$`)
	operators    = []string{"equals", "not_equals", "contains", "contains_word", "greater_than", "less_than"}
)

// Validate checks a definition against the catalogue and returns every
// problem it finds, in the order of the workflow, or nil when the definition
// can be saved. It does not look at the user: see Store for ownership and
// subscriptions.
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
	if c := def.Condition; c != nil {
		v.checkCondition(*c, len(def.Reactions)+1)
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
	case hasNUL(name):
		v.add(CodeInvalidCharacter, "", "name", "")
	case utf8.RuneCountInString(name) > maxNameLength:
		v.add(CodeTooLong, "", "name", "")
	}
}

// index records where each identifier sits and rejects the invalid and the
// repeated ones: a reference must name one node.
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

// capability finds the Action of a trigger or the REAction of a reaction.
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

// checkValue checks the type of a parameter. A text parameter takes any text
// with references. The other types take a value of that type, or one
// reference to an output of that type.
func (v *validator) checkValue(s step, p catalog.Parameter, value any) {
	text, isText := value.(string)
	if isText && hasNUL(text) {
		v.add(CodeInvalidCharacter, s.ID, p.Name, "")
		return
	}
	if p.Type == catalog.String {
		if !isText {
			v.add(CodeInvalidType, s.ID, p.Name, "")
			return
		}
		if p.Pattern != nil && !strings.Contains(text, "{{") && !strings.Contains(text, "}}") && !p.Pattern.MatchString(text) {
			v.add(CodeInvalidFormat, s.ID, p.Name, "")
			return
		}
		v.checkReferences(s.ID, s.order, s.branch, p.Name, text)
		return
	}
	if !isText {
		if !holds(p.Type, value) {
			v.add(CodeInvalidType, s.ID, p.Name, "")
		}
		return
	}
	// A text can only be one reference, which must produce the right type.
	whole := template.FindStringSubmatchIndex(text)
	if whole == nil || whole[0] != 0 || whole[1] != len(text) {
		v.add(CodeInvalidType, s.ID, p.Name, "")
		return
	}
	if output, ok := v.checkReferences(s.ID, s.order, s.branch, p.Name, text); ok && !compatible(p.Type, output) {
		v.add(CodeInvalidType, s.ID, p.Name, text)
	}
}

func holds(t catalog.ValueType, value any) bool {
	switch t {
	case catalog.Boolean:
		_, ok := value.(bool)
		return ok
	case catalog.Integer:
		_, ok := numeric.Integer(value)
		return ok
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

// compatible reports whether an output can feed a parameter. An integer is a
// number.
func compatible(parameter, output catalog.ValueType) bool {
	return parameter == output || (parameter == catalog.Number && output == catalog.Integer)
}

// checkReferences checks every {{ node.key }} of text, found in the field of
// node nodeID that sits at order on branch. When the text holds exactly one
// valid reference, it returns the type of that output.
func (v *validator) checkReferences(nodeID string, order int, b branch, field, text string) (catalog.ValueType, bool) {
	matches := template.FindAllStringSubmatch(text, -1)
	var last catalog.ValueType
	valid := 0
	for _, m := range matches {
		reference := m[0]
		parts := referencePat.FindStringSubmatch(strings.TrimSpace(m[1]))
		if parts == nil {
			v.add(CodeInvalidReference, nodeID, field, reference)
			continue
		}
		if output, ok := v.resolve(nodeID, order, b, field, reference, parts[1], parts[2]); ok {
			last = output
			valid++
		}
	}
	// What is left once the references are removed must not look like one.
	if rest := template.ReplaceAllString(text, ""); strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		v.add(CodeInvalidReference, nodeID, field, truncate(text))
	}
	return last, valid == 1 && len(matches) == 1
}

// resolve finds the output a reference names, if a node that runs before on
// the same path declares it.
func (v *validator) resolve(nodeID string, order int, b branch, field, reference, target, key string) (catalog.ValueType, bool) {
	at, exists := v.nodes[target]
	if !exists {
		v.add(CodeUnknownReference, nodeID, field, reference)
		return "", false
	}
	switch {
	case at.branch != mainPath && b != mainPath && at.branch != b:
		// The other branch of the condition never ran on this path.
		v.add(CodeUnreachableOutput, nodeID, field, reference)
		return "", false
	case at.order >= order:
		// The node itself, or one that runs later.
		v.add(CodeForwardReference, nodeID, field, reference)
		return "", false
	case at.branch != mainPath && b == mainPath:
		v.add(CodeUnreachableOutput, nodeID, field, reference)
		return "", false
	}
	output, declared := at.outputs[key]
	if !declared {
		v.add(CodeUnknownReference, nodeID, field, reference)
		return "", false
	}
	return output, true
}

// hasNUL reports whether text holds U+0000, which PostgreSQL cannot store in
// text or in jsonb: saving it would fail with a 500 instead of a refusal.
func hasNUL(text string) bool {
	return strings.ContainsRune(text, 0)
}

func truncate(text string) string {
	if utf8.RuneCountInString(text) <= maxReferenceEcho {
		return text
	}
	return string([]rune(text)[:maxReferenceEcho])
}

// checkCondition checks the condition, which sits at order: after the main
// path, before the branches.
func (v *validator) checkCondition(c Condition, order int) {
	if !slices.Contains(operators, c.Operator) {
		v.add(CodeInvalidOperator, c.ID, "operator", "")
	}
	for _, side := range []struct{ field, text string }{{"left", c.Left}, {"right", c.Right}} {
		if strings.TrimSpace(side.text) == "" && side.field == "left" {
			v.add(CodeRequired, c.ID, side.field, "")
			continue
		}
		if hasNUL(side.text) {
			v.add(CodeInvalidCharacter, c.ID, side.field, "")
			continue
		}
		v.checkReferences(c.ID, order, mainPath, side.field, side.text)
	}
}

// String describes a problem for logs and test failures.
func (p Problem) String() string {
	return fmt.Sprintf("%s node=%q field=%q reference=%q", p.Code, p.NodeID, p.Field, p.Reference)
}
