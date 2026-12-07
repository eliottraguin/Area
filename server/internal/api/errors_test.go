package api_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eliottraguin/area/server/internal/api"
	"github.com/eliottraguin/area/server/internal/platform/health"
)

func serve(t *testing.T, req *http.Request) (*httptest.ResponseRecorder, api.Problem) {
	t.Helper()
	srv := api.NewServer(health.NewChecker(), slog.New(slog.DiscardHandler))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type = %q (status %d, body %s)", ct, rec.Code, rec.Body)
	}
	var problem api.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body)
	}
	if problem.Status != rec.Code {
		t.Fatalf("problem status = %d, response status = %d", problem.Status, rec.Code)
	}
	return rec, problem
}

// An anonymous caller learns nothing about the parameters it sends.
func TestSessionIsCheckedBeforeTheParameters(t *testing.T) {
	for _, path := range []string{
		"/workflows/not-a-uuid",
		"/runs/not-a-uuid",
		workflowPath + "/runs?limit=abc",
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			t.Run(method+" "+path, func(t *testing.T) {
				rec, _ := serve(t, httptest.NewRequest(method, path, nil))
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
				}
			})
		}
	}
}

func TestUnknownRouteIsAProblem(t *testing.T) {
	rec, _ := serve(t, httptest.NewRequest(http.MethodGet, "/nothing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestWrongMethodIsAProblem(t *testing.T) {
	for path, allow := range map[string]string{
		"/health":   "GET, HEAD",
		"/sessions": "POST",
		"/account":  "GET, HEAD",
	} {
		t.Run(path, func(t *testing.T) {
			rec, _ := serve(t, httptest.NewRequest(http.MethodPatch, path, nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
			}
			if got := rec.Header().Get("Allow"); got != allow {
				t.Fatalf("Allow = %q, want %q", got, allow)
			}
		})
	}
}

func TestBadBodiesHideTheParserError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		status int
		detail string
	}{
		{"malformed", `{"email":1}`, http.StatusBadRequest, "invalid request body"},
		{"too large", `{"email":"` + strings.Repeat("a", 2<<20) + `"}`, http.StatusRequestEntityTooLarge, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/accounts", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec, problem := serve(t, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			detail := ""
			if problem.Detail != nil {
				detail = *problem.Detail
			}
			if detail != tc.detail {
				t.Fatalf("detail = %q, want %q", detail, tc.detail)
			}
		})
	}
}
