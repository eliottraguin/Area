package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/eliottraguin/area/server/internal/platform/buildinfo"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// Server implements StrictServerInterface.
type Server struct {
	health *health.Checker
	logger *slog.Logger
}

var _ StrictServerInterface = (*Server)(nil)

// NewServer wires the handlers to their dependencies.
func NewServer(checker *health.Checker, logger *slog.Logger) *Server {
	return &Server{health: checker, logger: logger}
}

// Handler returns the HTTP handler serving the API and its OpenAPI description.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Get("/openapi.json", s.serveSpec)

	strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.logger.ErrorContext(r.Context(), "handler failed", "path", r.URL.Path, "error", err)
			s.writeProblem(w, http.StatusInternalServerError, "Internal Server Error", "")
		},
	})
	return HandlerWithOptions(strict, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			s.writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		},
	})
}

// GetHealth reports every dependency check.
func (s *Server) GetHealth(ctx context.Context, _ GetHealthRequestObject) (GetHealthResponseObject, error) {
	results, healthy := s.health.Run(ctx)
	body := Health{Status: Ok, Checks: make([]HealthCheck, 0, len(results))}
	for _, r := range results {
		check := HealthCheck{Name: r.Name, Status: Ok, DurationMs: r.Duration.Milliseconds()}
		if r.Err != nil {
			check.Status = Failing
			reason := sanitize(r.Err)
			check.Error = &reason
		}
		body.Checks = append(body.Checks, check)
	}
	if !healthy {
		body.Status = Failing
		return GetHealth503JSONResponse(body), nil
	}
	return GetHealth200JSONResponse(body), nil
}

// GetVersion reports the build information of the running binary.
func (s *Server) GetVersion(_ context.Context, _ GetVersionRequestObject) (GetVersionResponseObject, error) {
	info := buildinfo.Get()
	return GetVersion200JSONResponse{Version: info.Version, Commit: info.Commit}, nil
}

func (s *Server) serveSpec(w http.ResponseWriter, _ *http.Request) {
	spec, err := GetSpecJSON()
	if err != nil {
		s.writeProblem(w, http.StatusInternalServerError, "Internal Server Error", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(spec)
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

// sanitize keeps health errors short and free of connection details: only
// timeouts are named, everything else is reported as unavailable.
func sanitize(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "unavailable"
}
