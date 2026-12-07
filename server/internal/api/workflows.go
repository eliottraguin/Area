package api

import (
	"context"
	"net/http"
)

// The workflow operations are described by the contract but not implemented
// yet.

// ListWorkflows is not implemented yet.
func (s *Server) ListWorkflows(context.Context, ListWorkflowsRequestObject) (ListWorkflowsResponseObject, error) {
	return ListWorkflowsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// CreateWorkflow is not implemented yet.
func (s *Server) CreateWorkflow(context.Context, CreateWorkflowRequestObject) (CreateWorkflowResponseObject, error) {
	return CreateWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// GetWorkflow is not implemented yet.
func (s *Server) GetWorkflow(context.Context, GetWorkflowRequestObject) (GetWorkflowResponseObject, error) {
	return GetWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// ReplaceWorkflow is not implemented yet.
func (s *Server) ReplaceWorkflow(context.Context, ReplaceWorkflowRequestObject) (ReplaceWorkflowResponseObject, error) {
	return ReplaceWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// SetWorkflowEnabled is not implemented yet.
func (s *Server) SetWorkflowEnabled(context.Context, SetWorkflowEnabledRequestObject) (SetWorkflowEnabledResponseObject, error) {
	return SetWorkflowEnableddefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}

// DeleteWorkflow is not implemented yet.
func (s *Server) DeleteWorkflow(context.Context, DeleteWorkflowRequestObject) (DeleteWorkflowResponseObject, error) {
	return DeleteWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
