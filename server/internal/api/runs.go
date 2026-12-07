package api

import (
	"context"
	"net/http"
)

// The run history operations are described by the contract but not
// implemented yet.

// ListRuns is not implemented yet.
func (s *Server) ListRuns(context.Context, ListRunsRequestObject) (ListRunsResponseObject, error) {
	return ListRunsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// GetRun is not implemented yet.
func (s *Server) GetRun(context.Context, GetRunRequestObject) (GetRunResponseObject, error) {
	return GetRundefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
