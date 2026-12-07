package api

import (
	"context"
	"net/http"
)

// The subscription operations are described by the contract but not
// implemented yet.

// ListSubscriptions is not implemented yet.
func (s *Server) ListSubscriptions(context.Context, ListSubscriptionsRequestObject) (ListSubscriptionsResponseObject, error) {
	return ListSubscriptionsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// SubscribeToService is not implemented yet.
func (s *Server) SubscribeToService(context.Context, SubscribeToServiceRequestObject) (SubscribeToServiceResponseObject, error) {
	return SubscribeToServicedefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// UnsubscribeFromService is not implemented yet.
func (s *Server) UnsubscribeFromService(context.Context, UnsubscribeFromServiceRequestObject) (UnsubscribeFromServiceResponseObject, error) {
	return UnsubscribeFromServicedefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
