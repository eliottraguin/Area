package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// unknownFieldError is how encoding/json words a property that the target type
// does not have.
var unknownFieldError = regexp.MustCompile(`^json: unknown field (".*")$`)

// checkWorkflowBody refuses a workflow whose JSON does not say what the
// contract requires, with a 422 that names the field.
//
// The generated decoder loses two things. It drops a property that the
// contract does not describe: a condition inside a branch, which no node can
// hold, would vanish and the server would save a different graph than the one
// the builder sent. And it turns a missing or null string into "", so a
// condition without `right` would be saved as one that compares with an empty
// text. Both are answered here, before decoding, while the presence of each
// field can still be seen.
func (s *Server) checkWorkflowBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !writesWorkflow(r) {
			next.ServeHTTP(w, r)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			s.invalidBody(w, r, err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))

		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var draft any = &WorkflowDraft{}
		switch {
		case r.Method == http.MethodPatch:
			draft = &WorkflowState{}
		case importsWorkflow(r):
			draft = &WorkflowImport{}
		}
		// Any other decoding error is left to the generated handler, which
		// answers it as it does for every operation.
		if match := unknownFieldError.FindStringSubmatch(errString(decoder.Decode(draft))); match != nil {
			if field, err := strconv.Unquote(match[1]); err == nil {
				writeRejected(w, []FieldError{{Code: "unknown_field", Field: field}})
				return
			}
		}
		if r.Method == http.MethodPatch {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				s.invalidBody(w, r, err)
				return
			}
			if missing := absent(fields, "", "enabled"); len(missing) > 0 {
				writeRejected(w, missing)
				return
			}
		} else if importsWorkflow(r) {
			if missing := missingImportFields(data); len(missing) > 0 {
				writeRejected(w, missing)
				return
			}
		} else if missing := missingFields(data); len(missing) > 0 {
			writeRejected(w, missing)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// missingFields lists the required properties that the body leaves out or sets
// to null, in the order of the workflow. A value of the wrong type is not its
// concern: the generated decoder refuses it.
func missingFields(data []byte) []FieldError {
	var draft map[string]json.RawMessage
	if json.Unmarshal(data, &draft) != nil {
		return nil
	}
	var out []FieldError
	out = append(out, absent(draft, "", "name", "trigger", "reactions")...)
	out = append(out, missingInNode(draft["trigger"])...)
	for _, n := range rawArray(draft["reactions"]) {
		out = append(out, missingInNode(n)...)
	}
	var condition map[string]json.RawMessage
	if json.Unmarshal(draft["condition"], &condition) != nil {
		return out
	}
	out = append(out, absent(condition, rawID(condition), "id", "left", "operator", "right", "then", "else")...)
	for _, branch := range []string{"then", "else"} {
		for _, n := range rawArray(condition[branch]) {
			out = append(out, missingInNode(n)...)
		}
	}
	return out
}

// missingImportFields is missingFields for an import, which holds a workflow
// and the file it comes from.
func missingImportFields(data []byte) []FieldError {
	var body, template map[string]json.RawMessage
	if json.Unmarshal(data, &body) != nil {
		return nil
	}
	out := absent(body, "", "template", "workflow")
	if raw, ok := body["workflow"]; ok {
		out = append(out, missingFields(raw)...)
	}
	if json.Unmarshal(body["template"], &template) != nil || template == nil {
		return out
	}
	return append(out, absent(template, "", "format", "version", "services", "inputs", "workflow", "checksum")...)
}

func importsWorkflow(r *http.Request) bool {
	return r.Method == http.MethodPost && routePath(r) == "/workflows/import"
}

func missingInNode(raw json.RawMessage) []FieldError {
	var node map[string]json.RawMessage
	if json.Unmarshal(raw, &node) != nil {
		return nil
	}
	return absent(node, rawID(node), "id", "service_id", "capability_id", "parameters")
}

// absent reports each of fields that object leaves out or sets to null, for
// the node nodeID, or for the workflow when nodeID is empty.
func absent(object map[string]json.RawMessage, nodeID string, fields ...string) []FieldError {
	var out []FieldError
	for _, field := range fields {
		if value, ok := object[field]; !ok || string(bytes.TrimSpace(value)) == "null" {
			e := FieldError{Code: "required", Field: field}
			if nodeID != "" {
				e.NodeId = &nodeID
			}
			out = append(out, e)
		}
	}
	return out
}

func rawID(object map[string]json.RawMessage) string {
	var id string
	_ = json.Unmarshal(object["id"], &id)
	return id
}

func rawArray(raw json.RawMessage) []json.RawMessage {
	var items []json.RawMessage
	_ = json.Unmarshal(raw, &items)
	return items
}

func writeRejected(w http.ResponseWriter, errs []FieldError) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(ValidationProblem(rejectedFields(errs)))
}

func writesWorkflow(r *http.Request) bool {
	path := routePath(r)
	switch r.Method {
	case http.MethodPost:
		return path == "/workflows" || importsWorkflow(r)
	case http.MethodPut, http.MethodPatch:
		id, found := strings.CutPrefix(path, "/workflows/")
		return found && id != "" && !strings.Contains(id, "/")
	}
	return false
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
