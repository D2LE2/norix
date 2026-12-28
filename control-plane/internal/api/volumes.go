package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgtype"
)

func isUUID(text string) bool {
	var id pgtype.UUID
	return id.Scan(text) == nil && id.Valid
}

// volumeChange checks who asks. Everything that changes a volume needs the owner or admin role.
func volumeChange(ctx context.Context, workloadID, volumeName string) (auth.SessionIdentity, db.AuditActor, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return identity, db.AuditActor{}, err
	}
	if err := requireMutator(identity); err != nil {
		return identity, db.AuditActor{}, err
	}
	if !isUUID(workloadID) || strings.TrimSpace(volumeName) == "" {
		return identity, db.AuditActor{}, invalidArgument("workload_id and volume_name are required")
	}
	return identity, db.AuditActor{UserID: identity.UserID, Email: identity.Email}, nil
}

func volumeError(what string, err error) error {
	if mapped := placementFailedPrecondition(err); mapped != nil {
		return mapped
	}
	switch {
	case errors.Is(err, db.ErrVolumeOperation), errors.Is(err, db.ErrWorkloadDeleting):
		return failedPrecondition(err.Error())
	case strings.Contains(err.Error(), "workload not found"):
		return connect.NewError(connect.CodeNotFound, "workload not found")
	}
	return internalError(what, err)
}

func (service WorkloadService) BackupWorkloadVolume(ctx context.Context, request *paasv1.BackupWorkloadVolumeRequest) (*paasv1.BackupWorkloadVolumeResponse, error) {
	identity, actor, err := volumeChange(ctx, request.GetWorkloadId(), request.GetVolumeName())
	if err != nil {
		return nil, err
	}
	id, err := db.StartVolumeBackup(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), strings.TrimSpace(request.GetVolumeName()), actor)
	if err != nil {
		return nil, volumeError("back up volume", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.BackupWorkloadVolumeResponse{OpId: id, Status: "pending"}, nil
}

func (service WorkloadService) DeleteWorkloadVolume(ctx context.Context, request *paasv1.DeleteWorkloadVolumeRequest) (*paasv1.DeleteWorkloadVolumeResponse, error) {
	identity, actor, err := volumeChange(ctx, request.GetWorkloadId(), request.GetVolumeName())
	if err != nil {
		return nil, err
	}
	if !request.GetConfirm() {
		return nil, invalidArgument("confirm must be true to delete volume data")
	}
	op, err := db.EnqueueVolumeDelete(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), request.GetVolumeName(), actor)
	if err != nil {
		if mapped := placementFailedPrecondition(err); mapped != nil {
			return nil, mapped
		}
		return nil, invalidArgument(err.Error())
	}
	return &paasv1.DeleteWorkloadVolumeResponse{OpId: op.ID, Status: "pending"}, nil
}

func (service WorkloadService) RestoreWorkloadVolume(ctx context.Context, request *paasv1.RestoreWorkloadVolumeRequest) (*paasv1.RestoreWorkloadVolumeResponse, error) {
	identity, actor, err := volumeChange(ctx, request.GetWorkloadId(), request.GetVolumeName())
	if err != nil {
		return nil, err
	}
	if !request.GetConfirm() && !request.GetNewVolume() {
		return nil, invalidArgument("confirm must be true to replace the data of a volume")
	}
	id, err := db.RestoreVolume(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), strings.TrimSpace(request.GetVolumeName()),
		strings.TrimSpace(request.GetBackupId()), db.RestoreHow{NewVolume: request.GetNewVolume(), StopApp: request.GetStopApp()}, actor)
	if err != nil {
		return nil, volumeError("restore volume", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.RestoreWorkloadVolumeResponse{OpId: id, Status: "pending"}, nil
}

func (service WorkloadService) SetWorkloadVolumeBackups(ctx context.Context, request *paasv1.SetWorkloadVolumeBackupsRequest) (*paasv1.SetWorkloadVolumeBackupsResponse, error) {
	identity, actor, err := volumeChange(ctx, request.GetWorkloadId(), request.GetVolumeName())
	if err != nil {
		return nil, err
	}
	plan, err := db.SetVolumeBackupPlan(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), strings.TrimSpace(request.GetVolumeName()),
		request.GetSchedule(), request.GetKeep(), actor)
	if err != nil {
		return nil, volumeError("set volume backups", err)
	}
	return &paasv1.SetWorkloadVolumeBackupsResponse{Plan: volumePlanToProto(plan)}, nil
}

func (service WorkloadService) DeleteWorkloadVolumeBackup(ctx context.Context, request *paasv1.DeleteWorkloadVolumeBackupRequest) (*paasv1.DeleteWorkloadVolumeBackupResponse, error) {
	identity, actor, err := volumeChange(ctx, request.GetWorkloadId(), request.GetBackupId())
	if err != nil {
		return nil, err
	}
	if err := db.DeleteVolumeBackup(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), request.GetBackupId(), actor); err != nil {
		return nil, volumeError("delete volume backup", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.DeleteWorkloadVolumeBackupResponse{}, nil
}

func (service WorkloadService) ListWorkloadVolumeBackups(ctx context.Context, request *paasv1.ListWorkloadVolumeBackupsRequest) (*paasv1.ListWorkloadVolumeBackupsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if !isUUID(request.GetWorkloadId()) {
		return nil, invalidArgument("workload_id is required")
	}
	operations, plans, err := db.ListVolumeOperations(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId())
	if err != nil {
		return nil, internalError("list volume backups", err)
	}
	out := &paasv1.ListWorkloadVolumeBackupsResponse{}
	for _, op := range operations {
		out.Operations = append(out.Operations, &paasv1.VolumeOperation{
			Id: op.ID, Kind: op.Kind, VolumeName: op.Volume, Status: op.Status, BackupId: op.BackupID, Error: op.Error,
			SizeBytes: op.SizeBytes, Sha256: op.SHA256, Remote: op.Remote, Scheduled: op.Scheduled, NodeName: op.NodeName, SafetyId: op.SafetyID,
			CreatedAt: op.CreatedAt.UTC().Format(time.RFC3339), FinishedAt: optionalTime(op.FinishedAt),
		})
	}
	for _, plan := range plans {
		out.Plans = append(out.Plans, volumePlanToProto(plan))
	}
	return out, nil
}

func volumePlanToProto(plan db.VolumeBackupPlan) *paasv1.VolumeBackupPlan {
	return &paasv1.VolumeBackupPlan{VolumeName: plan.Volume, Schedule: plan.Schedule, Keep: plan.Keep, NextAt: optionalTime(plan.NextAt)}
}

func optionalTime(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}
