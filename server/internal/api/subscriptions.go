package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/eliottraguin/area/server/internal/connections"
)

type consentResponse struct {
	SubscribeToService202JSONResponse
	cookie *http.Cookie
}

func (r consentResponse) VisitSubscribeToServiceResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.cookie)
	return r.SubscribeToService202JSONResponse.VisitSubscribeToServiceResponse(w)
}

func oauthCookieName(state string) string {
	hash := sha256.Sum256([]byte(state))
	return "area_oauth_" + hex.EncodeToString(hash[:16])
}

// The subscription operations are described by the contract but not
// implemented yet.

// ListSubscriptions is not implemented yet.
func (s *Server) ListSubscriptions(context.Context, ListSubscriptionsRequestObject) (ListSubscriptionsResponseObject, error) {
	return ListSubscriptionsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// SubscribeToService starts a configured service's authorization flow.
func (s *Server) SubscribeToService(ctx context.Context, req SubscribeToServiceRequestObject) (SubscribeToServiceResponseObject, error) {
	provider, configured := s.oauthProviders[req.ServiceId]
	if !configured {
		for _, service := range s.catalogue {
			if service.ID == req.ServiceId {
				return SubscribeToServicedefaultApplicationProblemPlusJSONResponse{Body: Problem{Title: http.StatusText(http.StatusServiceUnavailable), Status: http.StatusServiceUnavailable}, StatusCode: http.StatusServiceUnavailable}, nil
			}
		}
		return SubscribeToService404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: NotFoundApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusNotFound), Status: http.StatusNotFound}}, nil
	}
	if s.accounts == nil || provider == nil {
		return SubscribeToServicedefaultApplicationProblemPlusJSONResponse{Body: Problem{Title: http.StatusText(http.StatusServiceUnavailable), Status: http.StatusServiceUnavailable}, StatusCode: http.StatusServiceUnavailable}, nil
	}
	if req.Body == nil || req.Body.ReturnUrl == nil || *req.Body.ReturnUrl != provider.ReturnURL() {
		return SubscribeToService422ApplicationProblemPlusJSONResponse{invalidField("return_url", "invalid_return_url")}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return SubscribeToService401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	state, proof, err := connections.CreateWebState(ctx, s.accounts.pool, session.token, req.ServiceId, *req.Body.ReturnUrl)
	if errors.Is(err, connections.ErrInvalidState) {
		return SubscribeToService401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		return nil, errors.New("start service authorization failed")
	}
	url := provider.AuthorizationURL(state)
	return consentResponse{SubscribeToService202JSONResponse: SubscribeToService202JSONResponse{AuthorizationUrl: url}, cookie: &http.Cookie{
		Name: oauthCookieName(state), Value: proof, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}}, nil
}

// UnsubscribeFromService is not implemented yet.
func (s *Server) UnsubscribeFromService(context.Context, UnsubscribeFromServiceRequestObject) (UnsubscribeFromServiceResponseObject, error) {
	return UnsubscribeFromServicedefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
