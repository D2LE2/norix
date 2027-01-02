package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DatabaseService struct {
	pool *pgxpool.Pool
}

func NewDatabaseService(pool *pgxpool.Pool) DatabaseService {
	return DatabaseService{pool: pool}
}

func managedDBEngine(engine paasv1.ManagedDatabaseEngine) string {
	switch engine {
	case paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_POSTGRES:
		return "postgres"
	case paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MYSQL:
		return "mysql"
	case paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MARIADB:
		return "mariadb"
	case paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_REDIS:
		return "redis"
	case paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MONGODB:
		return "mongodb"
	default:
		return ""
	}
}

func managedDBToProto(item db.ManagedDatabase) *paasv1.ManagedDatabase {
	out := &paasv1.ManagedDatabase{
		Id:              item.ID,
		ProjectId:       item.ProjectID,
		EnvironmentId:   item.EnvironmentID,
		EnvironmentName: item.EnvironmentName,
		Name:            item.Name,
		Status:          item.Status,
		NodeId:          item.NodeID,
		VolumePath:      item.VolumePath,
		BackupSchedule:  item.BackupSchedule,
		ConnectionUri:   item.ConnectionURI,
		HostPort:        item.HostPort,
		ContainerId:     item.ContainerID,
		LastError:       item.LastError,
		BackupKeep:      item.BackupKeep,
		MemoryLimitMb:   item.MemoryLimitMB,
	}
	if item.NextBackupAt != nil {
		out.NextBackupAt = item.NextBackupAt.Unix()
	}
	switch item.Engine {
	case "postgres":
		out.Engine = paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_POSTGRES
	case "mysql":
		out.Engine = paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MYSQL
	case "mariadb":
		out.Engine = paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MARIADB
	case "redis":
		out.Engine = paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_REDIS
	case "mongodb":
		out.Engine = paasv1.ManagedDatabaseEngine_MANAGED_DATABASE_ENGINE_MONGODB
	}
	if item.LastBackupAt != nil {
		out.LastBackupAt = item.LastBackupAt.Unix()
	}
	return out
}

func (service DatabaseService) ListManagedDatabases(ctx context.Context, request *paasv1.ListManagedDatabasesRequest) (*paasv1.ListManagedDatabasesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListManagedDatabases(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, internalError("list managed databases", err)
	}
	out := make([]*paasv1.ManagedDatabase, 0, len(items))
	for _, item := range items {
		out = append(out, managedDBToProto(item))
	}
	return &paasv1.ListManagedDatabasesResponse{Databases: out}, nil
}

func (service DatabaseService) CreateManagedDatabase(ctx context.Context, request *paasv1.CreateManagedDatabaseRequest) (*paasv1.CreateManagedDatabaseResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	engine := managedDBEngine(request.GetEngine())
	if engine == "" {
		return nil, invalidArgument("engine is required")
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, request.GetProjectId(), db.QuotaDelta{
		AdditionalDiskGB: 10, AdditionalMemoryMB: request.GetMemoryLimitMb(),
	}); err != nil {
		return nil, err
	}
	if err := requireNodeInHostedMode(ctx, service.pool, identity.OrganizationID); err != nil {
		return nil, err
	}
	item, err := db.CreateManagedDatabase(ctx, service.pool, identity.OrganizationID, request.GetProjectId(), request.GetEnvironmentId(), engine, request.GetName(), request.GetBackupSchedule(), request.GetMemoryLimitMb())
	if err != nil {
		if errors.Is(err, db.ErrEnvironmentInvalid) {
			return nil, environmentError("create managed database", err)
		}
		if errors.Is(err, db.ErrManagedOperation) ||
			strings.Contains(err.Error(), "required") ||
			strings.Contains(err.Error(), "unsupported") ||
			strings.Contains(err.Error(), "not implemented") ||
			strings.Contains(err.Error(), "encrypt") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("create managed database", err)
	}
	return &paasv1.CreateManagedDatabaseResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) GetManagedDatabase(ctx context.Context, request *paasv1.GetManagedDatabaseRequest) (*paasv1.GetManagedDatabaseResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(request.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.GetManagedDatabase(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, connect.NewError(connect.CodeNotFound, "managed database not found")
		}
		return nil, internalError("get managed database", err)
	}
	operations, err := db.ListManagedOperations(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		return nil, internalError("list database operations", err)
	}
	replicas, err := db.ListManagedReplicas(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		return nil, internalError("list database replicas", err)
	}
	response := &paasv1.GetManagedDatabaseResponse{Database: managedDBToProto(item)}
	for _, replica := range replicas {
		response.Replicas = append(response.Replicas, replicaToProto(replica))
	}
	if request.GetWithApps() {
		apps, err := db.ListManagedDatabaseApps(ctx, service.pool, identity.OrganizationID, item)
		if err != nil {
			return nil, internalError("list the apps of a database", err)
		}
		for _, app := range apps {
			response.Apps = append(response.Apps, &paasv1.ManagedDatabaseApp{Id: app.ID, Name: app.Name, Stays: app.Stays})
		}
	}
	for _, op := range operations {
		out := &paasv1.ManagedDatabaseOperation{
			Id: op.ID, Kind: op.Kind, Status: op.Status, BackupId: op.BackupID, File: op.File,
			Error: op.Error, Remote: op.Remote, SizeBytes: op.SizeBytes, CreatedAt: op.CreatedAt.Unix(),
			Scheduled: op.Scheduled,
		}
		if op.FinishedAt != nil {
			out.FinishedAt = op.FinishedAt.Unix()
		}
		response.Operations = append(response.Operations, out)
	}
	return response, nil
}

func (service DatabaseService) DeleteManagedDatabase(ctx context.Context, request *paasv1.DeleteManagedDatabaseRequest) (*paasv1.DeleteManagedDatabaseResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(request.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.DeleteManagedDatabase(ctx, service.pool, identity.OrganizationID, id)
	if err != nil {
		if errors.Is(err, db.ErrManagedOperation) {
			return nil, failedPrecondition(err.Error())
		}
		if strings.Contains(err.Error(), "not found") {
			return nil, connect.NewError(connect.CodeNotFound, err.Error())
		}
		return nil, internalError("delete managed database", err)
	}
	// Purged immediately (never assigned) — return a tombstone with deleting status.
	if item.ID == "" {
		return &paasv1.DeleteManagedDatabaseResponse{Database: &paasv1.ManagedDatabase{
			Id:     id,
			Status: "deleting",
		}}, nil
	}
	return &paasv1.DeleteManagedDatabaseResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) BackupManagedDatabase(ctx context.Context, request *paasv1.BackupManagedDatabaseRequest) (*paasv1.BackupManagedDatabaseResponse, error) {
	item, err := service.startOperation(ctx, request.GetId(), "backup", "")
	if err != nil {
		return nil, err
	}
	return &paasv1.BackupManagedDatabaseResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) RestoreManagedDatabase(ctx context.Context, request *paasv1.RestoreManagedDatabaseRequest) (*paasv1.RestoreManagedDatabaseResponse, error) {
	item, err := service.startOperation(ctx, request.GetId(), "restore", request.GetBackupId())
	if err != nil {
		return nil, err
	}
	return &paasv1.RestoreManagedDatabaseResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) startOperation(ctx context.Context, id, kind, backupID string) (db.ManagedDatabase, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return db.ManagedDatabase{}, err
	}
	if err := requireMutator(identity); err != nil {
		return db.ManagedDatabase{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return db.ManagedDatabase{}, invalidArgument("id is required")
	}
	item, err := db.StartManagedOperation(ctx, service.pool, identity.OrganizationID, id, kind, strings.TrimSpace(backupID), db.AuditActor{
		UserID: identity.UserID, Email: identity.Email,
	})
	switch {
	case errors.Is(err, db.ErrManagedOperation):
		return item, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case err != nil && strings.Contains(err.Error(), "not found"):
		return item, connect.NewError(connect.CodeNotFound, "managed database not found")
	case err != nil:
		return item, internalError(kind+" managed database", err)
	}
	return item, nil
}

func (service DatabaseService) SetManagedDatabaseBackups(ctx context.Context, request *paasv1.SetManagedDatabaseBackupsRequest) (*paasv1.SetManagedDatabaseBackupsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(request.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.SetManagedBackupPlan(ctx, service.pool, identity.OrganizationID, id, request.GetSchedule(), request.GetKeep(), db.AuditActor{
		UserID: identity.UserID, Email: identity.Email,
	})
	switch {
	case errors.Is(err, db.ErrManagedOperation):
		return nil, invalidArgument(err.Error())
	case err != nil && strings.Contains(err.Error(), "not found"):
		return nil, connect.NewError(connect.CodeNotFound, "managed database not found")
	case err != nil:
		return nil, internalError("set database backups", err)
	}
	return &paasv1.SetManagedDatabaseBackupsResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) SetManagedDatabaseMemory(ctx context.Context, request *paasv1.SetManagedDatabaseMemoryRequest) (*paasv1.SetManagedDatabaseMemoryResponse, error) {
	identity, actor, err := replicaCaller(ctx, request.GetId())
	if err != nil {
		return nil, err
	}
	item, err := db.GetManagedDatabase(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, replicaError("load the database", err)
	}
	more := request.GetMemoryLimitMb() - item.MemoryLimitMB
	if more > 0 {
		replicas, err := db.ListManagedReplicas(ctx, service.pool, identity.OrganizationID, item.ID)
		if err != nil {
			return nil, internalError("list database replicas", err)
		}
		copies := int64(1)
		for _, replica := range replicas {
			if replica.Status != "removing" && replica.Status != "old_primary" {
				copies++
			}
		}
		if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, item.ProjectID, db.QuotaDelta{AdditionalMemoryMB: more * copies}); err != nil {
			return nil, err
		}
	}
	if err := db.SetManagedDatabaseMemory(ctx, service.pool, identity.OrganizationID, item.ID, request.GetMemoryLimitMb(), actor); err != nil {
		return nil, replicaError("set the memory of a database", err)
	}
	item.MemoryLimitMB = request.GetMemoryLimitMb()
	NotifyDesiredChanged("")
	return &paasv1.SetManagedDatabaseMemoryResponse{Database: managedDBToProto(item)}, nil
}

func (service DatabaseService) DeleteManagedDatabaseBackup(ctx context.Context, request *paasv1.DeleteManagedDatabaseBackupRequest) (*paasv1.DeleteManagedDatabaseBackupResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	id, backupID := strings.TrimSpace(request.GetId()), strings.TrimSpace(request.GetBackupId())
	if id == "" || backupID == "" {
		return nil, invalidArgument("id and backup_id are required")
	}
	err := db.DeleteManagedBackup(ctx, service.pool, identity.OrganizationID, id, backupID, db.AuditActor{
		UserID: identity.UserID, Email: identity.Email,
	})
	switch {
	case errors.Is(err, db.ErrManagedOperation):
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case err != nil && strings.Contains(err.Error(), "not found"):
		return nil, connect.NewError(connect.CodeNotFound, "managed database not found")
	case err != nil:
		return nil, internalError("delete database backup", err)
	}
	return &paasv1.DeleteManagedDatabaseBackupResponse{}, nil
}

func (service DatabaseService) RevealManagedDatabaseUri(ctx context.Context, request *paasv1.RevealManagedDatabaseUriRequest) (*paasv1.RevealManagedDatabaseUriResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(request.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	uri, err := db.RevealManagedDatabaseURI(ctx, service.pool, identity.OrganizationID, id, db.AuditActor{
		UserID: identity.UserID, Email: identity.Email,
	})
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, connect.NewError(connect.CodeNotFound, "managed database not found")
		}
		return nil, internalError("reveal database uri", err)
	}
	return &paasv1.RevealManagedDatabaseUriResponse{ConnectionUri: uri}, nil
}
