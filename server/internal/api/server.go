package api

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/ai"
	"github.com/eliottraguin/area/server/internal/catalog"
	"github.com/eliottraguin/area/server/internal/connections"
	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/identity"
	"github.com/eliottraguin/area/server/internal/platform/buildinfo"
	"github.com/eliottraguin/area/server/internal/platform/health"
	"github.com/eliottraguin/area/server/internal/workflows"
)

//go:embed docs.html
var docsPage []byte

// Server implements StrictServerInterface.
type Server struct {
	oidc              *identity.OIDC
	health            *health.Checker
	catalogue         []catalog.Service
	logger            *slog.Logger
	accounts          *accountAccess
	workflows         *workflows.Store
	runs              *engine.History
	trustProxyHeaders bool
	oauthProviders    map[string]connections.OAuthProvider
	oauthTokenKey     *[32]byte
	workflowPollers   hooks.Pollers
	workflowPool      *pgxpool.Pool
	keyServices       []string
	modelPreview      ModelPreview
}

// ModelPreview gives the model and the request of a model node, false for
// anything else.
type ModelPreview func(serviceID, capability, text string) (string, ai.Request, bool)

// WithModelPreview enables previewing the model actions.
func (s *Server) WithModelPreview(preview ModelPreview) *Server {
	s.modelPreview = preview
	return s
}

// WithKeyServices names the services connected without consent, including the
// ones missing from the catalogue, so they can still be disconnected.
func (s *Server) WithKeyServices(ids []string) *Server {
	s.keyServices = ids
	return s
}

// WithOAuthTokenKey enables encrypted storage of service grants.
func (s *Server) WithOAuthTokenKey(key [32]byte) *Server {
	s.oauthTokenKey = &key
	return s
}

// WithOAuthProvider registers an authorization flow for a service.
func (s *Server) WithOAuthProvider(serviceID string, provider connections.OAuthProvider) *Server {
	if s.oauthProviders == nil {
		s.oauthProviders = make(map[string]connections.OAuthProvider)
	}
	s.oauthProviders[serviceID] = provider
	return s
}

var _ StrictServerInterface = (*Server)(nil)

// NewServer wires the handlers to their dependencies.
func NewServer(checker *health.Checker, catalogue []catalog.Service, logger *slog.Logger) *Server {
	return &Server{health: checker, catalogue: catalogue, logger: logger}
}

// Handler returns the HTTP handler serving the API and its OpenAPI description.
func (s *Server) Handler() http.Handler {
	protected, err := protectedOperations()
	if err != nil {
		panic(err) // the contract is compiled into the binary
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestSize(maxRequestBytes))
	// HEAD falls back to the GET route, as with the standard library router.
	r.Use(middleware.GetHead)
	r.Use(s.oidcBrowser)
	r.Use(s.requireSession(r, protected))
	r.Use(oauthBrowserProof)
	r.NotFound(s.notFound)
	r.MethodNotAllowed(s.methodNotAllowed(r))
	r.Get("/openapi.json", s.serveSpec)
	r.Get("/docs", serveDocs)

	strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: s.invalidBody,
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.logger.ErrorContext(r.Context(), "handler failed", "path", r.URL.Path, "error", err)
			s.writeProblem(w, http.StatusInternalServerError, "Internal Server Error", "")
		},
	})
	return HandlerWithOptions(strict, ChiServerOptions{
		BaseRouter:       r,
		Middlewares:      []MiddlewareFunc{withClientHost, s.checkWorkflowBody},
		ErrorHandlerFunc: s.invalidParameter,
	})
}

// GetHealth reports every dependency check.
func (s *Server) GetHealth(ctx context.Context, _ GetHealthRequestObject) (GetHealthResponseObject, error) {
	results, healthy := s.health.Run(ctx)
	body := Health{Status: Ok, Checks: make([]HealthCheck, 0, len(results))}
	for _, r := range results {
		check := HealthCheck{Name: r.Name, Required: !r.Optional, Status: Ok, DurationMs: r.Duration.Milliseconds()}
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

// docsPolicy lets the reference page load only the pinned bundle and call
// this server. Scalar injects its styles at runtime, hence 'unsafe-inline'
// for styles only.
const docsPolicy = "default-src 'none'; " +
	"script-src https://cdn.jsdelivr.net; " +
	"style-src 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// serveDocs serves the browsable API reference.
func serveDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", docsPolicy)
	_, _ = w.Write(docsPage)
}

// sanitize keeps health errors short and free of connection details: only
// timeouts and stale heartbeats are named, everything else is reported as
// unavailable.
func sanitize(err error) HealthCheckError {
	if errors.Is(err, context.DeadlineExceeded) {
		return HealthCheckErrorTimeout
	}
	if errors.Is(err, health.ErrStale) {
		return HealthCheckErrorStale
	}
	return HealthCheckErrorUnavailable
}
