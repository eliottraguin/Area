package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/eliottraguin/area/server/internal/catalog"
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

// ListSubscriptions lists the signed-in user's stored service grants.
func (s *Server) ListSubscriptions(ctx context.Context, _ ListSubscriptionsRequestObject) (ListSubscriptionsResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok || s.accounts == nil {
		return ListSubscriptions401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	services, err := connections.ListServices(ctx, s.accounts.pool, session.userID)
	if err != nil {
		return nil, errors.New("list service connections failed")
	}
	subscriptions := make([]Subscription, 0, len(services))
	for _, service := range services {
		subscription := Subscription{ServiceId: service.Service, Status: Active}
		if service.ReconnectRequired {
			subscription.Status = ReconnectRequired
			if service.ReconnectReason != nil {
				reason := SubscriptionReason(*service.ReconnectReason)
				subscription.Reason = &reason
			}
		}
		subscriptions = append(subscriptions, subscription)
	}
	return ListSubscriptions200JSONResponse{Subscriptions: subscriptions}, nil
}

// SubscribeToService starts a configured service's authorization flow.
func (s *Server) SubscribeToService(ctx context.Context, req SubscribeToServiceRequestObject) (SubscribeToServiceResponseObject, error) {
	for _, service := range s.catalogue {
		if service.ID == req.ServiceId && service.Connection != "" {
			return s.subscribeWithoutConsent(ctx, req, service.Connection)
		}
	}
	if req.Body != nil && req.Body.ApiKey != nil {
		return SubscribeToService422ApplicationProblemPlusJSONResponse{invalidField("api_key", "unexpected_api_key")}, nil
	}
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

const maxAPIKeyBytes = 512

// A key is later sent in an HTTP header: refuse spaces and control characters.
func validAPIKey(key string) bool {
	return key != "" && len(key) <= maxAPIKeyBytes &&
		strings.IndexFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

// subscribeWithoutConsent is active at once. The key is not checked with the
// provider: a wrong one fails the first node that uses it.
func (s *Server) subscribeWithoutConsent(ctx context.Context, req SubscribeToServiceRequestObject, kind catalog.Connection) (SubscribeToServiceResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return SubscribeToService401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if s.accounts == nil || s.oauthTokenKey == nil {
		return SubscribeToServicedefaultApplicationProblemPlusJSONResponse{Body: Problem{Title: http.StatusText(http.StatusServiceUnavailable), Status: http.StatusServiceUnavailable}, StatusCode: http.StatusServiceUnavailable}, nil
	}
	var secret string
	if req.Body != nil && req.Body.ApiKey != nil {
		secret = *req.Body.ApiKey
	}
	switch {
	case kind == catalog.ConnectionAPIKey && secret == "":
		return SubscribeToService422ApplicationProblemPlusJSONResponse{invalidField("api_key", "required")}, nil
	case kind == catalog.ConnectionAPIKey && !validAPIKey(secret):
		return SubscribeToService422ApplicationProblemPlusJSONResponse{invalidField("api_key", "invalid_api_key")}, nil
	case kind == catalog.ConnectionNone && secret != "":
		return SubscribeToService422ApplicationProblemPlusJSONResponse{invalidField("api_key", "unexpected_api_key")}, nil
	case kind == catalog.ConnectionNone:
		// The stored grant only records the subscription.
		secret = "none"
	}
	err := connections.StoreKey(ctx, s.accounts.pool, *s.oauthTokenKey, session.token, req.ServiceId, secret)
	if errors.Is(err, connections.ErrInvalidState) {
		return SubscribeToService401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		return nil, errors.New("store service subscription failed")
	}
	return SubscribeToService200JSONResponse{ServiceId: req.ServiceId, Status: Active}, nil
}

// UnsubscribeFromService revokes and removes the signed-in user's grant.
func (s *Server) UnsubscribeFromService(ctx context.Context, req UnsubscribeFromServiceRequestObject) (UnsubscribeFromServiceResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok || s.accounts == nil {
		return UnsubscribeFromService401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if slices.Contains(s.keyServices, req.ServiceId) {
		if err := connections.DeleteKey(ctx, s.accounts.pool, session.userID, req.ServiceId); err != nil {
			return nil, errors.New("disconnect service failed")
		}
		return UnsubscribeFromService204Response{}, nil
	}
	provider, configured := s.oauthProviders[req.ServiceId]
	known := configured
	for _, service := range s.catalogue {
		known = known || service.ID == req.ServiceId
	}
	if !known {
		return UnsubscribeFromService404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusNotFound), Status: http.StatusNotFound}}, nil
	}
	revoker, _ := provider.(connections.TokenRevoker)
	if err := connections.Disconnect(ctx, s.accounts.pool, s.oauthTokenKey, session.userID, req.ServiceId, revoker); err != nil {
		if errors.Is(err, connections.ErrRevocationFailed) {
			return UnsubscribeFromServicedefaultApplicationProblemPlusJSONResponse{Body: Problem{Title: http.StatusText(http.StatusBadGateway), Status: http.StatusBadGateway}, StatusCode: http.StatusBadGateway}, nil
		}
		return nil, errors.New("disconnect service failed")
	}
	return UnsubscribeFromService204Response{}, nil
}
