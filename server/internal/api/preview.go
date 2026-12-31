package api

import (
	"context"
	"net/http"
	"strings"
)

// PreviewReaction shows what a model node would send. Nothing is sent.
func (s *Server) PreviewReaction(_ context.Context, req PreviewReactionRequestObject) (PreviewReactionResponseObject, error) {
	notFound := PreviewReaction404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusNotFound), Status: http.StatusNotFound}}
	if s.modelPreview == nil || req.Body == nil {
		return notFound, nil
	}
	model, request, ok := s.modelPreview(req.ServiceId, req.CapabilityId, req.Body.Text)
	if !ok {
		return notFound, nil
	}
	// The same rule as when the node runs.
	if strings.TrimSpace(request.Input) == "" {
		return PreviewReaction422ApplicationProblemPlusJSONResponse{invalidField("text", "required")}, nil
	}
	return PreviewReaction200JSONResponse{Model: model, Instructions: request.Instructions, Input: request.Input}, nil
}
