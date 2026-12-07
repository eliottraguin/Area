package api

import (
	"context"
	"net/http"
)

// The account and session operations are described by the contract but not
// implemented yet.

func notImplemented() Problem {
	return Problem{Title: "Not Implemented", Status: http.StatusNotImplemented}
}

// RegisterAccount is not implemented yet.
func (s *Server) RegisterAccount(context.Context, RegisterAccountRequestObject) (RegisterAccountResponseObject, error) {
	return RegisterAccountdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// ConfirmAccount is not implemented yet.
func (s *Server) ConfirmAccount(context.Context, ConfirmAccountRequestObject) (ConfirmAccountResponseObject, error) {
	return ConfirmAccountdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// GetAccount is not implemented yet.
func (s *Server) GetAccount(context.Context, GetAccountRequestObject) (GetAccountResponseObject, error) {
	return GetAccountdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// CreateSession is not implemented yet.
func (s *Server) CreateSession(context.Context, CreateSessionRequestObject) (CreateSessionResponseObject, error) {
	return CreateSessiondefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// DeleteSession is not implemented yet.
func (s *Server) DeleteSession(context.Context, DeleteSessionRequestObject) (DeleteSessionResponseObject, error) {
	return DeleteSessiondefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
