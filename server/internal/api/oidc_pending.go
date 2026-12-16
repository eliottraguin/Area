package api

import "context"

func (s *Server) StartOIDC(ctx context.Context, req StartOIDCRequestObject) (StartOIDCResponseObject, error) {
	return StartOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) StartOIDCLink(ctx context.Context, req StartOIDCLinkRequestObject) (StartOIDCLinkResponseObject, error) {
	return StartOIDCLink503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) AuthorizeOIDC(ctx context.Context, req AuthorizeOIDCRequestObject) (AuthorizeOIDCResponseObject, error) {
	return AuthorizeOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) CompleteOIDC(ctx context.Context, req CompleteOIDCRequestObject) (CompleteOIDCResponseObject, error) {
	return CompleteOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) ExchangeOIDC(ctx context.Context, req ExchangeOIDCRequestObject) (ExchangeOIDCResponseObject, error) {
	return ExchangeOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) RegisterOIDC(ctx context.Context, req RegisterOIDCRequestObject) (RegisterOIDCResponseObject, error) {
	return RegisterOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}

func (s *Server) LinkOIDC(ctx context.Context, req LinkOIDCRequestObject) (LinkOIDCResponseObject, error) {
	return LinkOIDC503ApplicationProblemPlusJSONResponse{Title: "Service Unavailable", Status: 503}, nil
}
