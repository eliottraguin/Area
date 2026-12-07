package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// maxRequestBytes is far above any request of the contract.
const maxRequestBytes = 1 << 20

// The details sent to the caller are fixed texts: parser errors name Go types,
// so they only go to the log.

// invalidParameter answers a path or query parameter that cannot be parsed.
func (s *Server) invalidParameter(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.InfoContext(r.Context(), "invalid parameter", "path", r.URL.Path, "error", err)
	detail := "invalid request parameters"
	var format *InvalidParamFormatError
	if errors.As(err, &format) {
		detail = "invalid value for parameter " + format.ParamName
	}
	s.writeProblem(w, http.StatusBadRequest, "Bad Request", detail)
}

// invalidBody answers a request body that cannot be decoded.
func (s *Server) invalidBody(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.InfoContext(r.Context(), "invalid request body", "path", r.URL.Path, "error", err)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		s.writeProblem(w, http.StatusRequestEntityTooLarge, "Content Too Large", "")
		return
	}
	s.writeProblem(w, http.StatusBadRequest, "Bad Request", "invalid request body")
}

func (s *Server) notFound(w http.ResponseWriter, _ *http.Request) {
	s.writeProblem(w, http.StatusNotFound, "Not Found", "")
}

// methodNotAllowed also lists the accepted methods, as RFC 9110 requires.
func (s *Server) methodNotAllowed(routes *chi.Mux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{
			http.MethodGet, http.MethodHead, http.MethodPost,
			http.MethodPut, http.MethodPatch, http.MethodDelete,
		} {
			routed := method
			if method == http.MethodHead {
				routed = http.MethodGet // see middleware.GetHead
			}
			if routes.Match(chi.NewRouteContext(), routed, routePath(r)) {
				allowed = append(allowed, method)
			}
		}
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		s.writeProblem(w, http.StatusMethodNotAllowed, "Method Not Allowed", "")
	}
}

func (s *Server) writeProblem(w http.ResponseWriter, status int, title, detail string) {
	p := Problem{Title: title, Status: status}
	if detail != "" {
		p.Detail = &detail
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(p); err != nil {
		s.logger.Error("write problem", "error", err)
	}
}
