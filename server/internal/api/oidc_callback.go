package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/eliottraguin/area/server/internal/identity"
)

type oidcCookieKey struct{}

func browserCookie(state, value string, age int) *http.Cookie {
	return &http.Cookie{
		Name:  fmt.Sprintf("__Host-area-oidc-%x", sha256.Sum256([]byte(state))),
		Value: value, Path: "/", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

// Check the external URI using Caddy's stripped /api prefix only when the
// operator has explicitly enabled trusted proxy headers.
func (s *Server) matchesOIDCURI(r *http.Request) bool {
	scheme, prefix := "http", ""
	if r.TLS != nil {
		scheme = "https"
	}
	if s.trustProxyHeaders {
		scheme = r.Header.Get("X-Forwarded-Proto")
		prefix = "/api"
	}
	uri := scheme + "://" + r.Host + prefix + r.URL.EscapedPath()
	expected := s.oidc.CallbackURI()
	if strings.HasSuffix(r.URL.Path, "/authorize") {
		expected = strings.TrimSuffix(expected, "/callback") + "/authorize"
	}
	return uri == expected
}

func (s *Server) oidcBrowser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/oidc/") && !strings.HasPrefix(r.URL.Path, "/account/identities") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.oidc != nil && (strings.HasSuffix(r.URL.Path, "/callback") || strings.HasSuffix(r.URL.Path, "/authorize")) {
			query, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil || r.Method != http.MethodGet || !s.matchesOIDCURI(r) {
				s.writeProblem(w, 400, "Bad Request", "invalid OIDC request")
				return
			}
			for _, values := range query {
				if len(values) != 1 {
					s.writeProblem(w, 400, "Bad Request", "duplicate parameter")
					return
				}
			}
			if state := query.Get("state"); state != "" {
				cookie := browserCookie(state, "", -1)
				if c, err := r.Cookie(cookie.Name); err == nil {
					r = r.WithContext(context.WithValue(r.Context(), oidcCookieKey{}, c.Value))
					http.SetCookie(w, cookie)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type oidcRedirect struct {
	AuthorizeOIDC303Response
	cookie *http.Cookie
}

func (r oidcRedirect) VisitAuthorizeOIDCResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.AuthorizeOIDC303Response.VisitAuthorizeOIDCResponse(w)
}

func (s *Server) AuthorizeOIDC(ctx context.Context, req AuthorizeOIDCRequestObject) (AuthorizeOIDCResponseObject, error) {
	if s.oidc == nil || req.Provider != "google" {
		return AuthorizeOIDC503ApplicationProblemPlusJSONResponse(oidcProblem(errOIDCUnavailable)), nil
	}
	auth, err := s.oidc.Authorize(ctx, req.Params.Request)
	if err != nil {
		p := oidcProblem(err)
		return AuthorizeOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	return oidcRedirect{AuthorizeOIDC303Response{Headers: AuthorizeOIDC303ResponseHeaders{Location: auth.Location}}, browserCookie(auth.State, auth.Cookie, 600)}, nil
}

func (s *Server) CompleteOIDC(ctx context.Context, req CompleteOIDCRequestObject) (CompleteOIDCResponseObject, error) {
	if s.oidc == nil || req.Provider != "google" {
		return CompleteOIDC503ApplicationProblemPlusJSONResponse(oidcProblem(errOIDCUnavailable)), nil
	}
	params := req.Params
	if (params.Iss != nil && *params.Iss != s.oidc.Issuer()) ||
		(params.Code == nil) == (params.Error == nil) ||
		(params.Code != nil && *params.Code == "") ||
		(params.Error != nil && *params.Error == "") {
		return CompleteOIDC400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(oidcProblem(identity.ErrOIDCCallback))}, nil
	}
	var code string
	if params.Code != nil {
		code = *params.Code
	}
	cookie, _ := ctx.Value(oidcCookieKey{}).(string)
	location, err := s.oidc.Callback(ctx, params.State, cookie, code)
	if err != nil {
		p := oidcProblem(err)
		return CompleteOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	return CompleteOIDC303Response{Headers: CompleteOIDC303ResponseHeaders{Location: location}}, nil
}
