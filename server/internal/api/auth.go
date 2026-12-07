package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// protectedOperations lists, as "METHOD /path", the operations of the contract
// that are not opened to anonymous callers with `security: []`.
func protectedOperations() (map[string]bool, error) {
	doc, err := GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load the embedded contract: %w", err)
	}
	protected := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Security == nil || len(*op.Security) > 0 {
				protected[method+" "+path] = true
			}
		}
	}
	return protected, nil
}

// requireSession rejects every request to a protected operation. No session
// can be valid until sessions are stored, so the token is not read.
//
// It is a router middleware: the generated wrapper parses the parameters
// before its own middlewares, and an anonymous caller must get 401 first.
func (s *Server) requireSession(routes *chi.Mux, protected map[string]bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The route is not resolved yet, so look it up. The method is the
			// routed one: a HEAD request runs the GET operation.
			method := chi.RouteContext(r.Context()).RouteMethod
			if method == "" {
				method = r.Method
			}
			pattern := routes.Find(chi.NewRouteContext(), method, routePath(r))
			if !protected[method+" "+pattern] {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeProblem(w, http.StatusUnauthorized, "Unauthorized", "")
		})
	}
}

// routePath returns the path the router matches the request against.
func routePath(r *http.Request) string {
	if r.URL.RawPath != "" {
		return r.URL.RawPath
	}
	return r.URL.Path
}
