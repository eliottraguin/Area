package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/workflows"
)

const defaultRunsLimit, maxRunsLimit = 20, 100

// ListRuns lists the runs of a workflow of the signed-in user, newest first.
func (s *Server) ListRuns(ctx context.Context, request ListRunsRequestObject) (ListRunsResponseObject, error) {
	if s.runs == nil {
		return ListRunsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return ListRuns401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	limit := defaultRunsLimit
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	if limit < 1 || limit > maxRunsLimit {
		return ListRunsdefaultApplicationProblemPlusJSONResponse{Body: badRequest("invalid value for parameter limit"), StatusCode: http.StatusBadRequest}, nil
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	runs, next, err := s.runs.List(ctx, session.userID, request.WorkflowId.String(), limit, cursor)
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		return ListRuns404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	case errors.Is(err, engine.ErrInvalidCursor):
		return ListRunsdefaultApplicationProblemPlusJSONResponse{Body: badRequest("invalid value for parameter cursor"), StatusCode: http.StatusBadRequest}, nil
	case err != nil:
		return nil, err
	}
	list := RunList{Runs: make([]RunSummary, 0, len(runs))}
	for _, r := range runs {
		list.Runs = append(list.Runs, RunSummary{
			Id: uuidOf(r.ID), WorkflowId: uuidOf(r.WorkflowID), Status: RunStatus(r.Status),
			CreatedAt: r.CreatedAt.UTC(), StartedAt: utc(r.StartedAt), FinishedAt: utc(r.FinishedAt),
		})
	}
	if next != "" {
		list.NextCursor = &next
	}
	return ListRuns200JSONResponse(list), nil
}

// GetRun returns a run of the signed-in user with the result of each node.
func (s *Server) GetRun(ctx context.Context, request GetRunRequestObject) (GetRunResponseObject, error) {
	if s.runs == nil {
		return GetRundefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return GetRun401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	run, err := s.runs.Get(ctx, session.userID, request.RunId.String())
	if errors.Is(err, engine.ErrRunNotFound) {
		return GetRun404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	}
	if err != nil {
		return nil, err
	}
	out := Run{
		Id: uuidOf(run.ID), WorkflowId: uuidOf(run.WorkflowID), Status: RunStatus(run.Status),
		CreatedAt: run.CreatedAt.UTC(), StartedAt: utc(run.StartedAt), FinishedAt: utc(run.FinishedAt),
		Nodes: make([]NodeRun, 0, len(run.Nodes)),
	}
	for _, cp := range run.Nodes {
		out.Nodes = append(out.Nodes, nodeRunOf(cp))
	}
	return GetRun200JSONResponse(out), nil
}

func nodeRunOf(cp engine.Checkpoint) NodeRun {
	node := NodeRun{NodeId: cp.NodeID, Status: NodeRunStatus(cp.Status), Attempts: cp.Attempts}
	if !cp.StartedAt.IsZero() {
		node.StartedAt = utc(&cp.StartedAt)
	}
	if !cp.CompletedAt.IsZero() {
		node.FinishedAt = utc(&cp.CompletedAt)
	}
	// The output of a condition is its branch, which has its own field.
	if cp.Branch != "" {
		branch := NodeRunBranch(cp.Branch)
		node.Branch = &branch
	} else if len(cp.Output) > 0 {
		node.Outputs = &cp.Output
	}
	if cp.Error != nil {
		node.Error = &NodeError{Code: cp.Error.Code, Message: cp.Error.Message}
	}
	return node
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func badRequest(detail string) Problem {
	return Problem{Title: http.StatusText(http.StatusBadRequest), Status: http.StatusBadRequest, Detail: &detail}
}
