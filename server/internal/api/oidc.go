package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/eliottraguin/area/server/internal/identity"
)

func (s *Server) WithOIDC(service *identity.OIDC) *Server {
	s.oidc = service
	return s
}

var errOIDCUnavailable = errors.New("oidc_unavailable")

// Only public, stable codes cross the boundary. Database and token endpoint
// errors may contain credentials, so do not pass them to the HTTP logger.
func oidcProblem(err error) Problem {
	for _, public := range []struct {
		cause  error
		status int
	}{
		{errOIDCUnavailable, http.StatusServiceUnavailable},
		{identity.ErrOIDCCallback, http.StatusBadRequest},
		{identity.ErrOIDCProof, http.StatusBadRequest},
		{identity.ErrOIDCExpired, http.StatusBadRequest},
		{identity.ErrOIDCEmail, http.StatusBadRequest},
		{identity.ErrOIDCRecent, http.StatusForbidden},
		{identity.ErrIdentityLinked, http.StatusConflict},
		{identity.ErrProviderLinked, http.StatusConflict},
		{identity.ErrLinkRequired, http.StatusConflict},
		{identity.ErrOIDCProvider, http.StatusBadGateway},
	} {
		if errors.Is(err, public.cause) {
			code := public.cause.Error()
			return Problem{Status: public.status, Title: http.StatusText(public.status), Code: &code}
		}
	}
	return Problem{Status: http.StatusInternalServerError, Title: http.StatusText(http.StatusInternalServerError)}
}

func (s *Server) startOIDC(ctx context.Context, provider string, body *OIDCStart, token string) (OIDCAuthorization, error) {
	flow := s.oidc.Provider(provider)
	if flow == nil {
		return OIDCAuthorization{}, errOIDCUnavailable
	}
	location, err := flow.Start(ctx, string(body.Client), body.CodeChallenge, token)
	return OIDCAuthorization{AuthorizationUrl: location}, err
}

func (s *Server) StartOIDC(ctx context.Context, req StartOIDCRequestObject) (StartOIDCResponseObject, error) {
	response, err := s.startOIDC(ctx, string(req.Provider), req.Body, "")
	if err != nil {
		p := oidcProblem(err)
		return StartOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	return StartOIDC200JSONResponse(response), nil
}

func (s *Server) StartOIDCLink(ctx context.Context, req StartOIDCLinkRequestObject) (StartOIDCLinkResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return StartOIDCLink401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	response, err := s.startOIDC(ctx, string(req.Provider), req.Body, session.token)
	if errors.Is(err, identity.ErrInvalidSession) {
		return StartOIDCLink401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		p := oidcProblem(err)
		return StartOIDCLinkdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	return StartOIDCLink200JSONResponse(response), nil
}

func (s *Server) ExchangeOIDC(ctx context.Context, req ExchangeOIDCRequestObject) (ExchangeOIDCResponseObject, error) {
	if s.oidc == nil {
		return ExchangeOIDC503ApplicationProblemPlusJSONResponse(oidcProblem(errOIDCUnavailable)), nil
	}
	result, err := s.oidc.Exchange(ctx, req.Body.Code, req.Body.CodeVerifier)
	if errors.Is(err, identity.ErrInvalidSession) {
		return ExchangeOIDC401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		p := oidcProblem(err)
		return ExchangeOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	body := ExchangeOIDC200JSONResponse{Status: OIDCResultStatus(result.Status)}
	if result.Session != nil {
		session, err := sessionResponse(*result.Session)
		if err != nil {
			return nil, err
		}
		body.Session = &session
	} else {
		body.Proof = &result.Proof
		body.Email = &result.Email
		body.ExpiresAt = &result.ExpiresAt
	}
	return body, nil
}

func (s *Server) RegisterOIDC(ctx context.Context, req RegisterOIDCRequestObject) (RegisterOIDCResponseObject, error) {
	if s.oidc == nil {
		return RegisterOIDC503ApplicationProblemPlusJSONResponse(oidcProblem(errOIDCUnavailable)), nil
	}
	session, err := s.oidc.Register(ctx, req.Body.Proof, req.Body.CodeVerifier)
	if err != nil {
		p := oidcProblem(err)
		return RegisterOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	body, err := sessionResponse(session)
	return RegisterOIDC201JSONResponse(body), err
}

func (s *Server) LinkOIDC(ctx context.Context, req LinkOIDCRequestObject) (LinkOIDCResponseObject, error) {
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return LinkOIDC401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if s.oidc == nil {
		return LinkOIDC503ApplicationProblemPlusJSONResponse(oidcProblem(errOIDCUnavailable)), nil
	}
	err := s.oidc.Link(ctx, session.token, req.Body.Proof, req.Body.CodeVerifier)
	if errors.Is(err, identity.ErrInvalidSession) {
		return LinkOIDC401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if err != nil {
		p := oidcProblem(err)
		return LinkOIDCdefaultApplicationProblemPlusJSONResponse{Body: p, StatusCode: p.Status}, nil
	}
	return LinkOIDC204Response{}, nil
}
