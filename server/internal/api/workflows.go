package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
	"github.com/eliottraguin/area/server/internal/platform/health"
	"github.com/eliottraguin/area/server/internal/workflows"
)

// WithWorkflows enables saving workflows and reading their runs, before
// constructing the handler.
func (s *Server) WithWorkflows(pool *pgxpool.Pool) *Server {
	s.workflows = workflows.NewStore(pool, s.catalogue)
	s.workflowPool = pool
	s.runs = engine.NewHistory(pool)
	return s
}

func (s *Server) activePollingQueues(ctx context.Context) (map[string]bool, error) {
	if len(s.workflowPollers) == 0 {
		return nil, nil
	}
	var queues []string
	err := s.workflowPool.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT queue), '{}')
		FROM poll_worker_capabilities CROSS JOIN LATERAL unnest(queues) AS queue
		WHERE beat_at > clock_timestamp() - make_interval(secs => $1)`, health.WorkerHeartbeatMaxAge.Seconds()).Scan(&queues)
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(queues))
	for _, queue := range queues {
		active[queue] = true
	}
	return active, nil
}

func (s *Server) triggerAvailability(node workflows.Node, active map[string]bool, lookupErr error) *TriggerAvailability {
	if s.workflowPollers == nil {
		return nil
	}
	source := hooks.Source{Service: node.Service, Capability: node.Capability}
	state := TriggerAvailabilityUnavailable
	if s.workflowPollers[source] != nil {
		state = TriggerAvailabilityWaitingWorker
		if lookupErr != nil {
			// A readiness lookup must not turn a successfully committed
			// create or enable request into a misleading HTTP failure.
			state = TriggerAvailability("unknown")
			return &state
		}
		if active[source.Queue()] {
			state = TriggerAvailabilityAvailable
		}
	}
	return &state
}

func (s *Server) workflowResponse(ctx context.Context, w workflows.Workflow) Workflow {
	out := workflowOf(w)
	active, err := s.activePollingQueues(ctx)
	out.TriggerAvailability = s.triggerAvailability(w.Trigger, active, err)
	return out
}

// WithWorkflowPollers configures activation and exposes readiness separately
// from enabled state. Call after WithWorkflows.
func (s *Server) WithWorkflowPollers(pollers hooks.Pollers) *Server {
	s.workflowPollers = pollers
	allowed := make(map[string]bool, len(pollers))
	for source := range pollers {
		allowed[workflows.PollerKey(source.Service, source.Capability)] = true
	}
	s.workflows.WithPollers(allowed)
	return s
}

// ListWorkflows lists the workflows of the signed-in user.
func (s *Server) ListWorkflows(ctx context.Context, _ ListWorkflowsRequestObject) (ListWorkflowsResponseObject, error) {
	if s.workflows == nil {
		return ListWorkflowsdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return ListWorkflows401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	summaries, err := s.workflows.List(ctx, session.userID)
	if err != nil {
		return nil, err
	}
	list := WorkflowList{Workflows: make([]WorkflowSummary, 0, len(summaries))}
	active, availabilityErr := s.activePollingQueues(ctx)
	for _, w := range summaries {
		state := s.triggerAvailability(w.Trigger, active, availabilityErr)
		list.Workflows = append(list.Workflows, WorkflowSummary{Id: uuidOf(w.ID), Name: w.Name, Enabled: w.Enabled, TriggerAvailability: state})
	}
	return ListWorkflows200JSONResponse(list), nil
}

// CreateWorkflow validates and saves a new workflow.
func (s *Server) CreateWorkflow(ctx context.Context, request CreateWorkflowRequestObject) (CreateWorkflowResponseObject, error) {
	if s.workflows == nil {
		return CreateWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return CreateWorkflow401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if request.Body == nil {
		return CreateWorkflow422ApplicationProblemPlusJSONResponse{rejected([]workflows.Problem{{Code: workflows.CodeRequired, Field: "name"}})}, nil
	}
	saved, problems, err := s.workflows.Create(ctx, session.userID, definitionOf(*request.Body))
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return CreateWorkflow422ApplicationProblemPlusJSONResponse{rejected(problems)}, nil
	}
	out := s.workflowResponse(ctx, saved)
	return CreateWorkflow201JSONResponse(out), nil
}

// GetWorkflow returns a workflow of the signed-in user with its steps.
func (s *Server) GetWorkflow(ctx context.Context, request GetWorkflowRequestObject) (GetWorkflowResponseObject, error) {
	if s.workflows == nil {
		return GetWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return GetWorkflow401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	saved, err := s.workflows.Get(ctx, session.userID, request.WorkflowId.String())
	if errors.Is(err, workflows.ErrNotFound) {
		return GetWorkflow404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	}
	if err != nil {
		return nil, err
	}
	out := s.workflowResponse(ctx, saved)
	return GetWorkflow200JSONResponse(out), nil
}

// ReplaceWorkflow validates a new version of a workflow and saves it. A
// rejected version leaves the saved one as it was.
func (s *Server) ReplaceWorkflow(ctx context.Context, request ReplaceWorkflowRequestObject) (ReplaceWorkflowResponseObject, error) {
	if s.workflows == nil {
		return ReplaceWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return ReplaceWorkflow401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if request.Body == nil {
		return ReplaceWorkflow422ApplicationProblemPlusJSONResponse{rejected([]workflows.Problem{{Code: workflows.CodeRequired, Field: "name"}})}, nil
	}
	saved, problems, err := s.workflows.Replace(ctx, session.userID, request.WorkflowId.String(), definitionOf(*request.Body))
	if errors.Is(err, workflows.ErrNotFound) {
		return ReplaceWorkflow404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return ReplaceWorkflow422ApplicationProblemPlusJSONResponse{rejected(problems)}, nil
	}
	out := s.workflowResponse(ctx, saved)
	return ReplaceWorkflow200JSONResponse(out), nil
}

// uuidOf converts an identifier that the database generated.
func uuidOf(id string) uuid.UUID {
	parsed, _ := uuid.Parse(id)
	return parsed
}

func notFoundProblem() NotFoundApplicationProblemPlusJSONResponse {
	return NotFoundApplicationProblemPlusJSONResponse{Title: http.StatusText(http.StatusNotFound), Status: http.StatusNotFound}
}

// rejected is the structured answer the builder shows next to the nodes.
func rejected(problems []workflows.Problem) WorkflowRejectedApplicationProblemPlusJSONResponse {
	errs := make([]FieldError, 0, len(problems))
	for _, p := range problems {
		e := FieldError{Code: p.Code, Field: p.Field}
		if p.NodeID != "" {
			e.NodeId = &p.NodeID
		}
		if p.Reference != "" {
			e.Reference = &p.Reference
		}
		errs = append(errs, e)
	}
	return rejectedFields(errs)
}

func rejectedFields(errs []FieldError) WorkflowRejectedApplicationProblemPlusJSONResponse {
	return WorkflowRejectedApplicationProblemPlusJSONResponse{
		Title: "Workflow validation failed", Status: http.StatusUnprocessableEntity, Errors: errs,
	}
}

func definitionOf(d WorkflowDraft) workflows.Definition {
	def := workflows.Definition{Name: d.Name, Trigger: nodeOf(d.Trigger), Reactions: nodesOf(d.Reactions)}
	if c := d.Condition; c != nil {
		def.Condition = &workflows.Condition{
			ID: c.Id, Left: c.Left, Operator: string(c.Operator), Right: c.Right,
			Then: nodesOf(c.Then), Else: nodesOf(c.Else),
		}
	}
	return def
}

func nodeOf(n Node) workflows.Node {
	return workflows.Node{ID: n.Id, Service: n.ServiceId, Capability: n.CapabilityId, Parameters: n.Parameters}
}

func nodesOf(nodes []Node) []workflows.Node {
	out := make([]workflows.Node, len(nodes))
	for i, n := range nodes {
		out[i] = nodeOf(n)
	}
	return out
}

func workflowOf(w workflows.Workflow) Workflow {
	out := Workflow{
		Id: uuidOf(w.ID), Name: w.Name, Enabled: w.Enabled,
		Trigger: apiNode(w.Trigger), Reactions: apiNodes(w.Reactions),
	}
	if c := w.Condition; c != nil {
		out.Condition = &Condition{
			Id: c.ID, Left: c.Left, Operator: ConditionOperator(c.Operator), Right: c.Right,
			Then: apiNodes(c.Then), Else: apiNodes(c.Else),
		}
	}
	return out
}

func apiNode(n workflows.Node) Node {
	parameters := n.Parameters
	if parameters == nil {
		parameters = map[string]any{}
	}
	return Node{Id: n.ID, ServiceId: n.Service, CapabilityId: n.Capability, Parameters: parameters}
}

func apiNodes(nodes []workflows.Node) []Node {
	out := make([]Node, len(nodes))
	for i, n := range nodes {
		out[i] = apiNode(n)
	}
	return out
}

func (s *Server) SetWorkflowEnabled(ctx context.Context, request SetWorkflowEnabledRequestObject) (SetWorkflowEnabledResponseObject, error) {
	if s.workflows == nil {
		return SetWorkflowEnableddefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return SetWorkflowEnabled401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	if request.Body == nil {
		return SetWorkflowEnabled422ApplicationProblemPlusJSONResponse{rejected([]workflows.Problem{{Code: workflows.CodeRequired, Field: "enabled"}})}, nil
	}
	saved, problems, err := s.workflows.SetEnabled(ctx, session.userID, request.WorkflowId.String(), request.Body.Enabled)
	if errors.Is(err, workflows.ErrNotFound) {
		return SetWorkflowEnabled404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return SetWorkflowEnabled422ApplicationProblemPlusJSONResponse{rejected(problems)}, nil
	}
	out := s.workflowResponse(ctx, saved)
	return SetWorkflowEnabled200JSONResponse(out), nil
}

// DeleteWorkflow is not implemented yet.
func (s *Server) DeleteWorkflow(context.Context, DeleteWorkflowRequestObject) (DeleteWorkflowResponseObject, error) {
	return DeleteWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
}
