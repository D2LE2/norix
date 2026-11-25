package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func workloadVariableError(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrSharedVariableNotFound),
		errors.Is(err, db.ErrWorkloadVariableRefNotFound),
		errors.Is(err, db.ErrVariableStoreNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	default:
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "invalid") {
			return invalidArgument(msg)
		}
		if strings.Contains(msg, "workload not found") {
			return connect.NewError(connect.CodeNotFound, "workload not found")
		}
		return internalError(operation, err)
	}
}

func (service WorkloadService) ListApplicationSharedVariables(
	ctx context.Context,
	request *paasv1.ListApplicationSharedVariablesRequest,
) (*paasv1.ListApplicationSharedVariablesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	items, err := db.ListApplicationSharedVariables(ctx, service.pool, identity.OrganizationID, workloadID)
	if err != nil {
		return nil, workloadVariableError("list application variables", err)
	}
	out := make([]*paasv1.ScopedVariableEntry, 0, len(items))
	for _, item := range items {
		out = append(out, scopedVariableToProto(item))
	}
	return &paasv1.ListApplicationSharedVariablesResponse{Entries: out}, nil
}

func (service WorkloadService) UpsertApplicationSharedVariable(
	ctx context.Context,
	request *paasv1.UpsertApplicationSharedVariableRequest,
) (*paasv1.UpsertApplicationSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	stored, err := db.UpsertApplicationSharedVariable(
		ctx, service.pool, identity.OrganizationID, workloadID,
		request.GetKey(), request.GetValue(), request.GetIsSecret(),
	)
	if err != nil {
		return nil, workloadVariableError("upsert application variable", err)
	}
	secretFlag := "false"
	if request.GetIsSecret() {
		secretFlag = "true"
	}
	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "application_variable.upsert", "workload", workloadID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{
		"key":       strings.TrimSpace(request.GetKey()),
		"is_secret": secretFlag,
	})
	return &paasv1.UpsertApplicationSharedVariableResponse{Entry: scopedVariableToProto(stored)}, nil
}

func (service WorkloadService) DeleteApplicationSharedVariable(
	ctx context.Context,
	request *paasv1.DeleteApplicationSharedVariableRequest,
) (*paasv1.DeleteApplicationSharedVariableResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	if err := db.DeleteApplicationSharedVariable(ctx, service.pool, identity.OrganizationID, workloadID, request.GetKey()); err != nil {
		return nil, workloadVariableError("delete application variable", err)
	}
	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "application_variable.delete", "workload", workloadID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{
		"key": strings.TrimSpace(request.GetKey()),
	})
	return &paasv1.DeleteApplicationSharedVariableResponse{}, nil
}

func (service WorkloadService) ListWorkloadVariableRefs(
	ctx context.Context,
	request *paasv1.ListWorkloadVariableRefsRequest,
) (*paasv1.ListWorkloadVariableRefsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	items, err := db.ListWorkloadVariableRefs(ctx, service.pool, identity.OrganizationID, workloadID)
	if err != nil {
		return nil, workloadVariableError("list workload variable refs", err)
	}
	out := make([]*paasv1.WorkloadVariableRef, 0, len(items))
	for _, item := range items {
		out = append(out, workloadRefToProto(item))
	}
	return &paasv1.ListWorkloadVariableRefsResponse{Refs: out}, nil
}

func (service WorkloadService) UpsertWorkloadVariableRef(
	ctx context.Context,
	request *paasv1.UpsertWorkloadVariableRefRequest,
) (*paasv1.UpsertWorkloadVariableRefResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	ref, err := db.UpsertWorkloadVariableRef(
		ctx, service.pool, identity.OrganizationID, workloadID,
		request.GetStoreId(), request.GetEntryKey(), request.GetAlias(),
	)
	if err != nil {
		return nil, workloadVariableError("upsert workload variable ref", err)
	}
	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "workload_variable_ref.upsert", "workload", workloadID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{
		"store_id":  strings.TrimSpace(request.GetStoreId()),
		"entry_key": strings.TrimSpace(request.GetEntryKey()),
		"alias":     strings.TrimSpace(request.GetAlias()),
	})
	return &paasv1.UpsertWorkloadVariableRefResponse{Ref: workloadRefToProto(ref)}, nil
}

func (service WorkloadService) DeleteWorkloadVariableRef(
	ctx context.Context,
	request *paasv1.DeleteWorkloadVariableRefRequest,
) (*paasv1.DeleteWorkloadVariableRefResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	if err := db.DeleteWorkloadVariableRef(
		ctx, service.pool, identity.OrganizationID, workloadID,
		request.GetStoreId(), request.GetEntryKey(),
	); err != nil {
		return nil, workloadVariableError("delete workload variable ref", err)
	}
	_ = db.RecordAudit(ctx, service.pool, identity.OrganizationID, "workload_variable_ref.delete", "workload", workloadID, db.AuditActor{
		UserID: identity.UserID,
		Email:  identity.Email,
	}, map[string]string{
		"store_id":  strings.TrimSpace(request.GetStoreId()),
		"entry_key": strings.TrimSpace(request.GetEntryKey()),
	})
	return &paasv1.DeleteWorkloadVariableRefResponse{}, nil
}

func (service WorkloadService) ListSharedVariableCatalog(
	ctx context.Context,
	request *paasv1.ListSharedVariableCatalogRequest,
) (*paasv1.ListSharedVariableCatalogResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	workloadID := strings.TrimSpace(request.GetWorkloadId())
	if workloadID == "" {
		return nil, invalidArgument("workload_id is required")
	}
	items, err := db.ListSharedVariableCatalog(ctx, service.pool, identity.OrganizationID, workloadID)
	if err != nil {
		return nil, workloadVariableError("list shared variable catalog", err)
	}
	out := make([]*paasv1.SharedVariableCatalogItem, 0, len(items))
	for _, item := range items {
		out = append(out, &paasv1.SharedVariableCatalogItem{
			StoreId:   item.StoreID,
			ScopeType: string(item.ScopeType),
			ScopeId:   item.ScopeID,
			ScopeName: item.ScopeName,
			Key:       item.Key,
			IsSecret:  item.IsSecret,
		})
	}
	return &paasv1.ListSharedVariableCatalogResponse{Items: out}, nil
}

func workloadRefToProto(ref db.WorkloadVariableRef) *paasv1.WorkloadVariableRef {
	return &paasv1.WorkloadVariableRef{
		Id:        ref.ID,
		StoreId:   ref.StoreID,
		ScopeType: string(ref.ScopeType),
		ScopeId:   ref.ScopeID,
		EntryKey:  ref.EntryKey,
		Alias:     ref.Alias,
		IsSecret:  ref.IsSecret,
	}
}
