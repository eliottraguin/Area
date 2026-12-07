package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// publicOperations lists, as "METHOD /path", the operations that the contract
// opens to anonymous callers with `security: []`.
func publicOperations() (map[string]bool, error) {
	doc, err := GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load the embedded contract: %w", err)
	}
	public := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Security != nil && len(*op.Security) == 0 {
				public[method+" "+path] = true
			}
		}
	}
	return public, nil
}

// requireSession rejects every request to an operation that is not public.
// No session can be valid until sessions are stored, so the token is not read.
func (s *Server) requireSession(public map[string]bool) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The route, not the request: a HEAD request runs the GET operation.
			route := chi.RouteContext(r.Context())
			if public[route.RouteMethod+" "+route.RoutePattern()] {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeProblem(w, http.StatusUnauthorized, "Unauthorized", "")
		})
	}
}
