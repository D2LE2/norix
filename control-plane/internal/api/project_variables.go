package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/xiron902224/norix/control-plane/internal/db"
	paasv1 "github.com/xiron902224/norix/control-plane/internal/gen/v1"
)

func sharedVariableError(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrProjectNotFound):
		return connect.NewError(connect.CodeNotFound, "project not found")
	case errors.Is(err, db.ErrEnvironmentNotFound):
		return connect.NewError(connect.CodeNotFound, "environment not found")
	case errors.Is(err, db.ErrSharedVariableNotFound):
		return invalidArgument("key not found")
	default:
		msg := err.Error()
		if strings.Contains(msg, "required") {
			return invalidArgument(msg)
		}
		return internalError(operation, err)
	}
}

func (service ProjectService) ListProjectSharedVariables(
	ctx context.Context,
	request *paasv1.ListProjectSharedVariablesRequest,
) (*paasv1.ListProjectSharedVariablesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	items, err := db.ListProjectSharedVariables(ctx, service.pool, identity.OrganizationID, projectID)
	if err != nil {
		return nil, sharedVariableError("list project shared variables", err)
	}
	out := make([]*paasv1.ScopedVariableEntry, 0, len(items))
	for _, item := range items {
		out = append(out, scopedVariableToProto(item))
	}
	return &paasv1.ListProjectSharedVariablesResponse{Entries: out}, nil
}

func (service ProjectService) UpsertProjectSharedVariable(
	ctx context.Context,
	request *paasv1.UpsertProjectSharedVariableRequest,
) (*paasv1.UpsertProjectSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	stored, err := db.UpsertProjectSharedVariable(
		ctx,
		service.pool,
		identity.OrganizationID,
		projectID,
		request.GetKey(),
		request.GetValue(),
		request.GetIsSecret(),
	)
	if err != nil {
		return nil, sharedVariableError("upsert project shared variable", err)
	}
	return &paasv1.UpsertProjectSharedVariableResponse{Entry: scopedVariableToProto(stored)}, nil
}

func (service ProjectService) DeleteProjectSharedVariable(
	ctx context.Context,
	request *paasv1.DeleteProjectSharedVariableRequest,
) (*paasv1.DeleteProjectSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	if err := db.DeleteProjectSharedVariable(ctx, service.pool, identity.OrganizationID, projectID, request.GetKey()); err != nil {
		return nil, sharedVariableError("delete project shared variable", err)
	}
	return &paasv1.DeleteProjectSharedVariableResponse{}, nil
}

func (service ProjectService) ListEnvironmentSharedVariables(
	ctx context.Context,
	request *paasv1.ListEnvironmentSharedVariablesRequest,
) (*paasv1.ListEnvironmentSharedVariablesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	environmentID := strings.TrimSpace(request.GetEnvironmentId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	if environmentID == "" {
		return nil, invalidArgument("environment_id is required")
	}
	items, err := db.ListEnvironmentSharedVariables(ctx, service.pool, identity.OrganizationID, projectID, environmentID)
	if err != nil {
		return nil, sharedVariableError("list environment shared variables", err)
	}
	out := make([]*paasv1.ScopedVariableEntry, 0, len(items))
	for _, item := range items {
		out = append(out, scopedVariableToProto(item))
	}
	return &paasv1.ListEnvironmentSharedVariablesResponse{Entries: out}, nil
}

func (service ProjectService) UpsertEnvironmentSharedVariable(
	ctx context.Context,
	request *paasv1.UpsertEnvironmentSharedVariableRequest,
) (*paasv1.UpsertEnvironmentSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	environmentID := strings.TrimSpace(request.GetEnvironmentId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	if environmentID == "" {
		return nil, invalidArgument("environment_id is required")
	}
	stored, err := db.UpsertEnvironmentSharedVariable(
		ctx,
		service.pool,
		identity.OrganizationID,
		projectID,
		environmentID,
		request.GetKey(),
		request.GetValue(),
		request.GetIsSecret(),
	)
	if err != nil {
		return nil, sharedVariableError("upsert environment shared variable", err)
	}
	return &paasv1.UpsertEnvironmentSharedVariableResponse{Entry: scopedVariableToProto(stored)}, nil
}

func (service ProjectService) DeleteEnvironmentSharedVariable(
	ctx context.Context,
	request *paasv1.DeleteEnvironmentSharedVariableRequest,
) (*paasv1.DeleteEnvironmentSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	environmentID := strings.TrimSpace(request.GetEnvironmentId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	if environmentID == "" {
		return nil, invalidArgument("environment_id is required")
	}
	if err := db.DeleteEnvironmentSharedVariable(ctx, service.pool, identity.OrganizationID, projectID, environmentID, request.GetKey()); err != nil {
		return nil, sharedVariableError("delete environment shared variable", err)
	}
	return &paasv1.DeleteEnvironmentSharedVariableResponse{}, nil
}

func scopedVariableToProto(entry db.SharedVariableEntry) *paasv1.ScopedVariableEntry {
	masked := db.SharedVariableEntryForAPI(entry)
	return &paasv1.ScopedVariableEntry{
		Key:      masked.Key,
		Value:    masked.Value,
		IsSecret: masked.IsSecret,
	}
}