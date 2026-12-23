package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/eliottraguin/area/server/internal/workflows"
)

// The file format is described in docs/guides/workflow-templates.md.
const (
	templateFormat  = "area.workflow-template"
	templateVersion = 1
)

// ExportWorkflow returns a workflow of the signed-in user as a file to share.
func (s *Server) ExportWorkflow(ctx context.Context, request ExportWorkflowRequestObject) (ExportWorkflowResponseObject, error) {
	if s.workflows == nil {
		return ExportWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return ExportWorkflow401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	saved, err := s.workflows.Get(ctx, session.userID, request.WorkflowId.String())
	if errors.Is(err, workflows.ErrNotFound) {
		return ExportWorkflow404ApplicationProblemPlusJSONResponse{notFoundProblem()}, nil
	}
	if err != nil {
		return nil, err
	}
	template, err := s.templateOf(saved.Definition)
	if err != nil {
		return nil, err
	}
	return ExportWorkflow200JSONResponse(template), nil
}

// ImportWorkflow saves the workflow of a file for the signed-in user.
func (s *Server) ImportWorkflow(ctx context.Context, request ImportWorkflowRequestObject) (ImportWorkflowResponseObject, error) {
	if s.workflows == nil {
		return ImportWorkflowdefaultApplicationProblemPlusJSONResponse{Body: notImplemented(), StatusCode: http.StatusNotImplemented}, nil
	}
	session, ok := ctx.Value(principalKey{}).(principal)
	if !ok {
		return ImportWorkflow401ApplicationProblemPlusJSONResponse{unauthorized()}, nil
	}
	refused := func(problems ...workflows.Problem) (ImportWorkflowResponseObject, error) {
		return ImportWorkflow422ApplicationProblemPlusJSONResponse{rejected(problems)}, nil
	}
	if request.Body == nil {
		return refused(workflows.Problem{Code: workflows.CodeRequired, Field: "template"})
	}
	// The file is only checked: what is saved is what the recipient sends.
	_, problem, err := readTemplate(request.Body.Template)
	if err != nil {
		return nil, err
	}
	if problem != nil {
		return refused(*problem)
	}

	def := definitionOf(request.Body.Workflow)
	// Create checks the graph and the subscriptions, and writes in one
	// transaction.
	saved, problems, err := s.workflows.Create(ctx, session.userID, def)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		nameMissingServices(problems, def)
		return refused(problems...)
	}
	return ImportWorkflow201JSONResponse(s.workflowResponse(ctx, saved)), nil
}

func (s *Server) templateOf(def workflows.Definition) (WorkflowTemplate, error) {
	def, slots := s.workflows.Detach(def)
	full := workflowOf(workflows.Workflow{Definition: def})
	template := WorkflowTemplate{
		Format: templateFormat, Version: templateVersion, Services: def.Services(),
		Inputs: make([]TemplateInput, 0, len(slots)),
		Workflow: WorkflowDraft{
			Name: full.Name, Trigger: full.Trigger, Reactions: full.Reactions, Condition: full.Condition,
		},
	}
	for _, slot := range slots {
		template.Inputs = append(template.Inputs, TemplateInput{NodeId: slot.NodeID, Name: slot.Name})
	}
	var err error
	template.Checksum, err = checksum(template)
	return template, err
}

// readTemplate returns the definition of a file that this server can read and
// that nobody altered, or the reason to refuse it.
func readTemplate(template WorkflowTemplate) (workflows.Definition, *workflows.Problem, error) {
	refuse := func(code, field string) (workflows.Definition, *workflows.Problem, error) {
		return workflows.Definition{}, &workflows.Problem{Code: code, Field: field}, nil
	}
	if template.Format != templateFormat {
		return refuse(workflows.CodeInvalidTemplate, "format")
	}
	// Version 1 is the only one so far. A later version is converted here.
	if template.Version != templateVersion {
		return refuse(workflows.CodeUnsupportedVersion, "version")
	}
	want, err := checksum(template)
	if err != nil {
		return workflows.Definition{}, nil, err
	}
	if template.Checksum != want {
		return refuse(workflows.CodeChecksumMismatch, "checksum")
	}
	def := definitionOf(template.Workflow)
	if !slices.Equal(template.Services, def.Services()) {
		return refuse(workflows.CodeInvalidTemplate, "services")
	}
	return def, nil, nil
}

// checksum is the SHA-256 of the file without its checksum, written with
// sorted keys and no space, so that reformatting a file does not change it.
func checksum(template WorkflowTemplate) (string, error) {
	template.Checksum = ""
	encoded, err := json.Marshal(template)
	if err != nil {
		return "", fmt.Errorf("encode template: %w", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return "", fmt.Errorf("decode template: %w", err)
	}
	delete(document, "checksum")
	if encoded, err = json.Marshal(document); err != nil {
		return "", fmt.Errorf("encode template: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// nameMissingServices tells which service each missing subscription is for:
// the recipient does not know the nodes of a file they have not saved.
func nameMissingServices(problems []workflows.Problem, def workflows.Definition) {
	for i, p := range problems {
		if p.Code != workflows.CodeNotSubscribed {
			continue
		}
		for _, n := range def.Nodes() {
			if n.ID == p.NodeID {
				problems[i].Reference = n.Service
			}
		}
	}
}
