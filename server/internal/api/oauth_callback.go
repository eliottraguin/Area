package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/eliottraguin/area/server/internal/connections"
)

type oauthProofKey struct{}

// oauthBrowserProof reads the short-lived HttpOnly cookie set at consent start.
func oauthBrowserProof(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/oauth/") && strings.HasSuffix(r.URL.Path, "/callback") {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		if r.Method == http.MethodGet && len(r.URL.Query()["state"]) == 1 {
			state := r.URL.Query().Get("state")
			if cookie, err := r.Cookie(oauthCookieName(state)); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), oauthProofKey{}, cookie.Value))
			}
		}
		next.ServeHTTP(w, r)
	})
}

type callbackRedirect struct {
	CompleteServiceAuthorization303Response
	state string
}

func (r callbackRedirect) VisitCompleteServiceAuthorizationResponse(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.SetCookie(w, &http.Cookie{Name: oauthCookieName(r.state), Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	return r.CompleteServiceAuthorization303Response.VisitCompleteServiceAuthorizationResponse(w)
}

// CompleteServiceAuthorization handles the provider's browser redirect.
func (s *Server) CompleteServiceAuthorization(ctx context.Context, req CompleteServiceAuthorizationRequestObject) (CompleteServiceAuthorizationResponseObject, error) {
	provider, ok := s.oauthProviders[req.ServiceId]
	exchanger, canExchange := provider.(connections.OAuthCodeExchanger)
	if !ok || !canExchange || s.accounts == nil || s.oauthTokenKey == nil {
		return CompleteServiceAuthorization503ApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusServiceUnavailable), Status: http.StatusServiceUnavailable}, nil
	}
	if (req.Params.Code == nil) == (req.Params.Error == nil) || (req.Params.Code != nil && *req.Params.Code == "") {
		return CompleteServiceAuthorization400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: ProblemApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusBadRequest), Status: http.StatusBadRequest}}, nil
	}
	proof, _ := ctx.Value(oauthProofKey{}).(string)
	authorization, result, err := connections.CompleteWebConsent(ctx, s.accounts.pool, *s.oauthTokenKey, exchanger, req.Params.State, proof, req.ServiceId, req.Params.Code)
	if errors.Is(err, connections.ErrInvalidState) {
		return CompleteServiceAuthorization400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: ProblemApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusBadRequest), Status: http.StatusBadRequest}}, nil
	}
	if errors.Is(err, connections.ErrCodeExchange) {
		return CompleteServiceAuthorization502ApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusBadGateway), Status: http.StatusBadGateway}, nil
	}
	if err != nil {
		return nil, errors.New("complete OAuth request failed")
	}
	destination, err := url.Parse(authorization.ReturnURL)
	if err != nil {
		return nil, errors.New("invalid OAuth return URL")
	}
	query := destination.Query()
	query.Set("oauth", result)
	destination.RawQuery = query.Encode()
	return callbackRedirect{CompleteServiceAuthorization303Response: CompleteServiceAuthorization303Response{Headers: CompleteServiceAuthorization303ResponseHeaders{Location: destination.String()}}, state: req.Params.State}, nil
}
