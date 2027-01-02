package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func replicaToProto(r db.ManagedReplica) *paasv1.ManagedDatabaseReplica {
	out := &paasv1.ManagedDatabaseReplica{
		Id: r.ID, NodeId: r.NodeID, NodeName: r.NodeName, Status: r.Status, LastError: r.LastError, Connected: r.Connected,
		BehindBytes: r.BehindBytes, VolumeName: r.VolumeName, CreatedAt: r.CreatedAt.Unix(), Stopped: r.Stopped, SwitchError: r.SwitchError,
	}
	if r.SafeUntil != nil {
		out.SafeUntil = r.SafeUntil.Unix()
	}
	return out
}

// replicaCaller checks who asks and the id of the database.
func replicaCaller(ctx context.Context, id string) (auth.SessionIdentity, db.AuditActor, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return identity, db.AuditActor{}, err
	}
	if err := requireMutator(identity); err != nil {
		return identity, db.AuditActor{}, err
	}
	if strings.TrimSpace(id) == "" {
		return identity, db.AuditActor{}, invalidArgument("id is required")
	}
	return identity, db.AuditActor{UserID: identity.UserID, Email: identity.Email}, nil
}

func replicaError(what string, err error) error {
	switch {
	case errors.Is(err, db.ErrManagedOperation):
		return failedPrecondition(err.Error())
	case strings.Contains(err.Error(), "not found"):
		return connect.NewError(connect.CodeNotFound, err.Error())
	}
	return internalError(what, err)
}

func (service DatabaseService) AddManagedDatabaseReplica(ctx context.Context, request *paasv1.AddManagedDatabaseReplicaRequest) (*paasv1.AddManagedDatabaseReplicaResponse, error) {
	identity, actor, err := replicaCaller(ctx, request.GetId())
	if err != nil {
		return nil, err
	}
	item, err := db.GetManagedDatabase(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, replicaError("load the database", err)
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, item.ProjectID, db.QuotaDelta{AdditionalDiskGB: 10, AdditionalMemoryMB: item.MemoryLimitMB}); err != nil {
		return nil, err
	}
	replica, err := db.AddManagedReplica(ctx, service.pool, identity.OrganizationID, item.ID, request.GetNodeId(), actor)
	if err != nil {
		return nil, replicaError("add a replica", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.AddManagedDatabaseReplicaResponse{Replica: replicaToProto(replica)}, nil
}

func (service DatabaseService) RemoveManagedDatabaseReplica(ctx context.Context, request *paasv1.RemoveManagedDatabaseReplicaRequest) (*paasv1.RemoveManagedDatabaseReplicaResponse, error) {
	identity, actor, err := replicaCaller(ctx, request.GetId())
	if err != nil {
		return nil, err
	}
	if err := db.RemoveManagedReplica(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetReplicaId(), actor); err != nil {
		return nil, replicaError("remove a replica", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.RemoveManagedDatabaseReplicaResponse{}, nil
}

func (service DatabaseService) PromoteManagedDatabaseReplica(ctx context.Context, request *paasv1.PromoteManagedDatabaseReplicaRequest) (*paasv1.PromoteManagedDatabaseReplicaResponse, error) {
	identity, actor, err := replicaCaller(ctx, request.GetId())
	if err != nil {
		return nil, err
	}
	replica, err := db.PromoteManagedReplica(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetPrimaryIsLost(), actor)
	if err != nil {
		return nil, replicaError("promote a replica", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.PromoteManagedDatabaseReplicaResponse{Replica: replicaToProto(replica)}, nil
}
