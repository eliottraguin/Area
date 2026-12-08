package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/eliottraguin/area/server/internal/identity"
)

type principalKey struct{}

type principal struct {
	userID string
	token  string
}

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

// requireSession is a router middleware: the generated wrapper parses the parameters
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
			if method == http.MethodPost && pattern == "/sessions" {
				w.Header().Set("Cache-Control", "no-store")
			}
			if s.accountRateExceeded(w, r, pattern) {
				return
			}
			if !protected[method+" "+pattern] {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			token := bearerToken(r.Header)
			if s.accounts != nil && token != "" {
				userID, err := identity.ValidateSession(r.Context(), s.accounts.pool, token, time.Now().UTC())
				if err == nil {
					ctx := context.WithValue(r.Context(), principalKey{}, principal{userID: userID, token: token})
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if !errors.Is(err, identity.ErrInvalidSession) {
					s.logger.ErrorContext(r.Context(), "session lookup failed")
					s.writeProblem(w, http.StatusInternalServerError, "Internal Server Error", "")
					return
				}
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeProblem(w, http.StatusUnauthorized, "Unauthorized", "")
		})
	}
}

func bearerToken(header http.Header) string {
	values := header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.Contains(parts[1], ",") {
		return ""
	}
	return parts[1]
}

// routePath returns the path the router matches the request against.
func routePath(r *http.Request) string {
	if r.URL.RawPath != "" {
		return r.URL.RawPath
	}
	return r.URL.Path
}
