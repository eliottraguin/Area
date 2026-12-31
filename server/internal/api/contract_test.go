package api_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	"github.com/eliottraguin/area/server/connectors"
	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

// The contract test sends real requests to the real handler and validates
// every response (status, headers, body) against api/openapi.yaml. It fails
// when the implementation and the description disagree, and when an
// operation of the description has no case below.

type contractCase struct {
	name       string
	method     string
	path       string
	body       string
	checks     []health.Check
	wantStatus int
}

func passing(name string) health.Check {
	return health.Check{Name: name, Run: func(context.Context) error { return nil }}
}

func failing(name string) health.Check {
	return health.Check{Name: name, Run: func(context.Context) error { return errors.New("dial tcp 10.0.0.1:5432: secret detail") }}
}

func stale(name string) health.Check {
	return health.Check{Name: name, Run: func(context.Context) error { return health.ErrStale }}
}

func optional(check health.Check) health.Check {
	check.Optional = true
	return check
}

func slow(name string) health.Check {
	return health.Check{Name: name, Run: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }}
}

const credentials = `{"email":"ada@example.com","password":"correct horse battery staple"}`

const workflowPath = "/workflows/0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38"

const runPath = "/runs/7c2a9f14-6d3b-4e85-a1f7-8b0c5d9e2a46"

var cases = []contractCase{
	{name: "startOIDC without configuration", method: http.MethodPost, path: "/oidc/google/start", body: `{}`, wantStatus: http.StatusServiceUnavailable},
	{name: "startOIDCLink without configuration", method: http.MethodPost, path: "/account/identities/google/start", body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "authorizeOIDC without configuration", method: http.MethodGet, path: "/oidc/google/authorize?request=test", wantStatus: http.StatusServiceUnavailable},
	{name: "completeOIDC without configuration", method: http.MethodGet, path: "/oidc/google/callback?state=test&code=test", wantStatus: http.StatusServiceUnavailable},
	{name: "exchangeOIDC without configuration", method: http.MethodPost, path: "/oidc/exchange", body: `{}`, wantStatus: http.StatusServiceUnavailable},
	{name: "registerOIDC without configuration", method: http.MethodPost, path: "/oidc/register", body: `{}`, wantStatus: http.StatusServiceUnavailable},
	{name: "linkOIDC without configuration", method: http.MethodPost, path: "/account/identities", body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "health ok without checks", method: http.MethodGet, path: "/health", wantStatus: http.StatusOK},
	{name: "health ok", method: http.MethodGet, path: "/health", checks: []health.Check{passing("database")}, wantStatus: http.StatusOK},
	{name: "health failing", method: http.MethodGet, path: "/health", checks: []health.Check{passing("database"), failing("worker")}, wantStatus: http.StatusServiceUnavailable},
	{name: "health timeout", method: http.MethodGet, path: "/health", checks: []health.Check{slow("oidc")}, wantStatus: http.StatusServiceUnavailable},
	{name: "health stale worker", method: http.MethodGet, path: "/health", checks: []health.Check{passing("database"), stale("worker")}, wantStatus: http.StatusServiceUnavailable},
	{name: "health optional provider failing", method: http.MethodGet, path: "/health", checks: []health.Check{passing("database"), optional(failing("provider:gmail"))}, wantStatus: http.StatusOK},
	{name: "version", method: http.MethodGet, path: "/version", wantStatus: http.StatusOK},
	{name: "about", method: http.MethodGet, path: "/about.json", wantStatus: http.StatusOK},
	{name: "services", method: http.MethodGet, path: "/services", wantStatus: http.StatusOK},
	{name: "preview without a session", method: http.MethodPost, path: "/services/claude/reactions/summarize/preview", body: `{"text":"x"}`, wantStatus: http.StatusUnauthorized},
	{name: "oauth callback without provider", method: http.MethodGet, path: "/oauth/gmail/callback?state=test&code=test", wantStatus: http.StatusServiceUnavailable},
	{name: "subscriptions without a session", method: http.MethodGet, path: "/subscriptions", wantStatus: http.StatusUnauthorized},
	{name: "subscribe without a session", method: http.MethodPut, path: "/subscriptions/github", body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "unsubscribe without a session", method: http.MethodDelete, path: "/subscriptions/github", wantStatus: http.StatusUnauthorized},
	{name: "workflows without a session", method: http.MethodGet, path: "/workflows", wantStatus: http.StatusUnauthorized},
	{name: "create a workflow without a session", method: http.MethodPost, path: "/workflows", body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "workflow without a session", method: http.MethodGet, path: workflowPath, wantStatus: http.StatusUnauthorized},
	{name: "replace a workflow without a session", method: http.MethodPut, path: workflowPath, body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "enable a workflow without a session", method: http.MethodPatch, path: workflowPath, body: `{"enabled":true}`, wantStatus: http.StatusUnauthorized},
	{name: "delete a workflow without a session", method: http.MethodDelete, path: workflowPath, wantStatus: http.StatusUnauthorized},
	{name: "export a workflow without a session", method: http.MethodGet, path: workflowPath + "/export", wantStatus: http.StatusUnauthorized},
	{name: "import a workflow without a session", method: http.MethodPost, path: "/workflows/import", body: `{}`, wantStatus: http.StatusUnauthorized},
	{name: "runs without a session", method: http.MethodGet, path: workflowPath + "/runs?limit=1", wantStatus: http.StatusUnauthorized},
	{name: "run without a session", method: http.MethodGet, path: runPath, wantStatus: http.StatusUnauthorized},
	{name: "register", method: http.MethodPost, path: "/accounts", body: credentials, wantStatus: http.StatusNotImplemented},
	{name: "register with a malformed body", method: http.MethodPost, path: "/accounts", body: "{", wantStatus: http.StatusBadRequest},
	{name: "confirm", method: http.MethodPost, path: "/accounts/confirm", body: `{"email":"ada@example.test","code":"123456","password":"registration password"}`, wantStatus: http.StatusNotImplemented},
	{name: "sign in", method: http.MethodPost, path: "/sessions", body: credentials, wantStatus: http.StatusNotImplemented},
	{name: "account without a session", method: http.MethodGet, path: "/account", wantStatus: http.StatusUnauthorized},
	{name: "sign out without a session", method: http.MethodDelete, path: "/sessions/current", wantStatus: http.StatusUnauthorized},
}

// newServer builds the server with the connectors it ships with.
func newServer(t *testing.T, checks ...health.Check) *api.Server {
	t.Helper()
	catalogue, err := connectors.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	return api.NewServer(health.NewChecker(checks...), catalogue, slog.New(slog.DiscardHandler))
}

func loadRouter(t *testing.T) (*openapi3.T, routers.Router) {
	t.Helper()
	doc, err := api.GetSpec()
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec is invalid: %v", err)
	}
	doc.Servers = nil // match paths regardless of the host used by httptest
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	return doc, router
}

func TestContract(t *testing.T) {
	doc, router := loadRouter(t)
	covered := map[string]bool{}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, tc.checks...)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantStatus, rec.Body)
			}
			if bytes.Contains(rec.Body.Bytes(), []byte("secret detail")) {
				t.Fatalf("response leaks the underlying error: %s", rec.Body)
			}

			route := checkResponseContract(t, router, req, rec)
			covered[route.Method+" "+route.Path] = true
		})
	}

	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if !covered[method+" "+path] {
				t.Errorf("operation %s %s has no contract test case", method, path)
			}
		}
	}
}

// The OIDC helpers drive both start routes, the authorization and callback
// redirects, and the exchange. Every response goes through checkResponseContract.
func TestContractOIDCSuccess(t *testing.T) {
	a := newOIDCApp(t, "http://example.com")
	choice := a.decision("alice", "", "account_choice_required")
	a.post("/oidc/register", "", choice, http.StatusCreated, nil)
	a.post("/oidc/exchange", "", a.callback("alice", "web", ""), http.StatusOK, nil)

	a.localSession("local@example.test", "local")
	link := a.decision("bob", "local", "account_link_required")
	a.post("/account/identities", "local", link, http.StatusNoContent, nil)
}

func checkResponseContract(t *testing.T, router routers.Router, req *http.Request, rec *httptest.ResponseRecorder) *routers.Route {
	t.Helper()
	route, pathParams, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("request is not described by the contract: %v", err)
	}

	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req, PathParams: pathParams, Route: route,
		},
		Status: rec.Code,
		Header: rec.Header(),
		Body:   io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true, // undocumented status codes fail
			MultiError:            true,
		},
	}
	if err := openapi3filter.ValidateResponse(t.Context(), input); err != nil {
		t.Fatalf("response contract for %s %s: %v", route.Method, route.Path, err)
	}
	return route
}

func TestSpecIsServed(t *testing.T) {
	srv := newServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if _, err := openapi3.NewLoader().LoadFromData(rec.Body.Bytes()); err != nil {
		t.Fatalf("served description does not parse: %v", err)
	}
}

func TestReferenceIsServed(t *testing.T) {
	srv := newServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content type = %q", ct)
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("the reference page has no Content-Security-Policy")
	}
	body := rec.Body.String()
	// Relative, so the page also works behind Caddy under /api.
	if !strings.Contains(body, `data-url="openapi.json"`) {
		t.Fatal("the reference page does not load the served description")
	}
	if !strings.Contains(body, `integrity="sha384-`) {
		t.Fatal("the reference bundle is not pinned with Subresource Integrity")
	}
}

// HEAD must answer like GET without a body (RFC 9110, section 9.3.2), as the
// standard library router did: monitors and proxies probe URLs with it.
func TestHeadAnswersLikeGet(t *testing.T) {
	srv := newServer(t)
	for _, path := range []string{"/health", "/version", "/openapi.json", "/docs"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodHead, path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("HEAD %s: status = %d, want %d", path, rec.Code, http.StatusOK)
			}
		})
	}
}

// Until sessions are stored, no token can open a protected operation.
func TestProtectedOperationsRejectAnyToken(t *testing.T) {
	srv := newServer(t)
	for _, target := range []struct{ method, path string }{
		{http.MethodGet, "/account"},
		{http.MethodHead, "/account"},
		{http.MethodDelete, "/sessions/current"},
		{http.MethodGet, "/subscriptions"},
		{http.MethodPut, "/subscriptions/github"},
		{http.MethodDelete, "/subscriptions/github"},
		{http.MethodGet, "/workflows"},
		{http.MethodPost, "/workflows"},
		{http.MethodGet, workflowPath},
		{http.MethodPut, workflowPath},
		{http.MethodPatch, workflowPath},
		{http.MethodDelete, workflowPath},
		{http.MethodGet, workflowPath + "/runs"},
		{http.MethodGet, runPath},
	} {
		t.Run(target.method+" "+target.path, func(t *testing.T) {
			req := httptest.NewRequest(target.method, target.path, nil)
			req.Header.Set("Authorization", "Bearer made-up-token")
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
			}
		})
	}
}
