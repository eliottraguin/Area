// Package catalog is the registry of what the connectors offer. Discovery
// responses are built from it, so it only holds descriptors that are valid.
package catalog

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// ValueType is the type of a parameter or of an output.
type ValueType string

const (
	String  ValueType = "string"
	Integer ValueType = "integer"
	Number  ValueType = "number"
	Boolean ValueType = "boolean"
)

// Service describes a connector. Saved workflows refer to the identifiers,
// which must never change; names and descriptions are display text.
type Service struct {
	ID          string
	Name        string
	Description string
	Actions     []Capability
	Reactions   []Capability
}

// Capability is an Action or a REAction.
type Capability struct {
	ID          string
	Description string
	Parameters  []Parameter
	// Outputs are the keys that later nodes can reuse.
	Outputs map[string]ValueType
}

// Parameter is a value the user fills in when configuring a node.
type Parameter struct {
	Name        string
	Type        ValueType
	Required    bool
	Description string
}

// Registry holds the services of the server.
type Registry struct {
	services []Service
}

// Parameter names and output keys are written in {{ node.key }} references,
// so a dot is only allowed in capability identifiers.
var (
	namePattern         = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	capabilityIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
)

// New registers the services, in the order they are listed to clients. It
// reports every invalid descriptor at once.
func New(services ...Service) (*Registry, error) {
	var errs []error
	seen := map[string]bool{}
	for _, service := range services {
		if seen[service.ID] {
			errs = append(errs, fmt.Errorf("service %q is registered twice", service.ID))
		}
		seen[service.ID] = true
		errs = append(errs, validateService(service)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("invalid catalogue: %w", err)
	}
	return &Registry{services: clone(services)}, nil
}

// Services returns a copy of the registered services.
func (r *Registry) Services() []Service {
	return clone(r.services)
}

func validateService(s Service) []error {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("service %q: "+format, append([]any{s.ID}, args...)...))
	}
	if !namePattern.MatchString(s.ID) {
		fail("the identifier must match %s", namePattern)
	}
	if blank(s.Name) || blank(s.Description) {
		fail("a name and a description are required")
	}
	if len(s.Actions)+len(s.Reactions) == 0 {
		fail("no Action nor REAction")
	}
	// A workflow node names a capability by its identifier alone, so Actions
	// and REActions share one namespace.
	seen := map[string]bool{}
	for _, c := range slices.Concat(s.Actions, s.Reactions) {
		if !capabilityIDPattern.MatchString(c.ID) {
			fail("capability %q: the identifier must match %s", c.ID, capabilityIDPattern)
		}
		if seen[c.ID] {
			fail("capability %q is declared twice", c.ID)
		}
		seen[c.ID] = true
		if blank(c.Description) {
			fail("capability %q: a description is required", c.ID)
		}
		parameters := map[string]bool{}
		for _, p := range c.Parameters {
			if !namePattern.MatchString(p.Name) {
				fail("capability %q: parameter %q must match %s", c.ID, p.Name, namePattern)
			}
			if parameters[p.Name] {
				fail("capability %q: parameter %q is declared twice", c.ID, p.Name)
			}
			parameters[p.Name] = true
			if !p.Type.valid() {
				fail("capability %q: parameter %q has the unknown type %q", c.ID, p.Name, p.Type)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(c.Outputs)) {
			if !namePattern.MatchString(key) {
				fail("capability %q: output %q must match %s", c.ID, key, namePattern)
			}
			if !c.Outputs[key].valid() {
				fail("capability %q: output %q has the unknown type %q", c.ID, key, c.Outputs[key])
			}
		}
	}
	return errs
}

func (t ValueType) valid() bool {
	return slices.Contains([]ValueType{String, Integer, Number, Boolean}, t)
}

func blank(s string) bool {
	return strings.TrimSpace(s) == ""
}

func clone(services []Service) []Service {
	out := slices.Clone(services)
	for i := range out {
		out[i].Actions = cloneCapabilities(out[i].Actions)
		out[i].Reactions = cloneCapabilities(out[i].Reactions)
	}
	return out
}

func cloneCapabilities(capabilities []Capability) []Capability {
	out := slices.Clone(capabilities)
	for i := range out {
		out[i].Parameters = slices.Clone(out[i].Parameters)
		out[i].Outputs = maps.Clone(out[i].Outputs)
	}
	return out
}
