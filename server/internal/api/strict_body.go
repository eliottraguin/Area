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

// rejectUnknownWorkflowFields refuses a workflow whose JSON holds a property
// that the contract does not describe, with a 422 that names it.
//
// The generated decoder drops such a property. A condition inside a branch,
// which no node can hold, would vanish and the server would save a different
// graph than the one the builder sent, so nested conditions would not be
// rejected.
func (s *Server) rejectUnknownWorkflowFields(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !savesWorkflow(r) {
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
		var draft WorkflowDraft
		// Any other decoding error is left to the generated handler, which
		// answers it as it does for every operation.
		if match := unknownFieldError.FindStringSubmatch(errString(decoder.Decode(&draft))); match != nil {
			if field, err := strconv.Unquote(match[1]); err == nil {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(ValidationProblem(rejectedFields([]FieldError{{Code: "unknown_field", Field: field}})))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// savesWorkflow reports whether the request is a POST /workflows or a
// PUT /workflows/{workflow_id}, the two operations that take a WorkflowDraft.
func savesWorkflow(r *http.Request) bool {
	path := routePath(r)
	switch r.Method {
	case http.MethodPost:
		return path == "/workflows"
	case http.MethodPut:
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
