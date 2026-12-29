package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func environmentToProto(item db.Environment) *paasv1.Environment {
	return &paasv1.Environment{
		Id:        item.ID,
		ProjectId: item.ProjectID,
		Name:      item.Name,
		Slug:      item.Slug,
		Isolated:  item.Isolated,
		CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func environmentError(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrEnvironmentInvalid):
		msg := strings.TrimPrefix(err.Error(), db.ErrEnvironmentInvalid.Error()+": ")
		return invalidArgument(msg)
	case errors.Is(err, db.ErrEnvironmentNotFound):
		return connect.NewError(connect.CodeNotFound, "environment not found")
	case errors.Is(err, db.ErrEnvironmentInUse):
		return connect.NewError(connect.CodeFailedPrecondition, "environment still has applications, Compose apps or databases")
	default:
		return internalError(operation, err)
	}
}

func (service ProjectService) CreateEnvironment(ctx context.Context, request *paasv1.CreateEnvironmentRequest) (*paasv1.CreateEnvironmentResponse, error) {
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
	item, err := db.CreateEnvironment(ctx, service.pool, identity.OrganizationID, projectID, request.GetName(), request.GetSlug(), db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	})
	if err != nil {
		return nil, environmentError("create environment", err)
	}
	return &paasv1.CreateEnvironmentResponse{Environment: environmentToProto(item)}, nil
}

func (service ProjectService) ListEnvironments(ctx context.Context, request *paasv1.ListEnvironmentsRequest) (*paasv1.ListEnvironmentsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	items, err := db.ListEnvironments(ctx, service.pool, identity.OrganizationID, projectID)
	if err != nil {
		return nil, environmentError("list environments", err)
	}
	out := make([]*paasv1.Environment, 0, len(items))
	for _, item := range items {
		out = append(out, environmentToProto(item))
	}
	return &paasv1.ListEnvironmentsResponse{Environments: out}, nil
}

func (service ProjectService) UpdateEnvironment(ctx context.Context, request *paasv1.UpdateEnvironmentRequest) (*paasv1.UpdateEnvironmentResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	item, err := db.UpdateEnvironment(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetName(), request.GetSlug(), db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	})
	if err != nil {
		return nil, environmentError("update environment", err)
	}
	return &paasv1.UpdateEnvironmentResponse{Environment: environmentToProto(item)}, nil
}

func (service ProjectService) DeleteEnvironment(ctx context.Context, request *paasv1.DeleteEnvironmentRequest) (*paasv1.DeleteEnvironmentResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.GetId()) == "" {
		return nil, invalidArgument("id is required")
	}
	if err := db.DeleteEnvironment(ctx, service.pool, identity.OrganizationID, request.GetId(), db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}); err != nil {
		return nil, environmentError("delete environment", err)
	}
	return &paasv1.DeleteEnvironmentResponse{}, nil
}
