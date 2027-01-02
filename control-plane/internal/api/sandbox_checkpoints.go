package api

import (
	"context"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// Points where a sandbox can go back to, and where others can start (#487). Each one is a copy that is only of it.

func checkpointToProto(item db.SandboxSnapshot, current string) *paasv1.SandboxCheckpoint {
	return &paasv1.SandboxCheckpoint{
		Id: item.ID, SandboxId: item.SandboxID, ParentId: item.ParentID, Label: item.Label, Metadata: item.Metadata, Memory: item.Memory,
		State: item.State, Message: item.Message, SizeBytes: item.SizeBytes, CreatedAt: item.CreatedAt.Unix(), Current: item.ID == current,
	}
}

func (service SandboxService) checkpoint(ctx context.Context, org, id, label string, metadata map[string]string, filesOnly bool, keep int32) (db.Sandbox, db.SandboxSnapshot, error) {
	item, err := db.GetSandbox(ctx, service.pool, org, id)
	if err == nil && (keep < 0 || keep > db.MaxCheckpoints) {
		err = db.SandboxProblemf(db.SandboxInvalid, "keep has to be between 1 and %d, or 0 for all of them", db.MaxCheckpoints)
	}
	if err != nil {
		return item, db.SandboxSnapshot{}, err
	}
	memory := !filesOnly && db.CheckSandboxCopy(item, true) == nil
	made, err := service.makeCopy(ctx, org, item, memory, func() (db.SandboxSnapshot, error) {
		return db.AddCheckpoint(ctx, service.pool, org, item, label, metadata, memory)
	})
	if err != nil {
		return item, made, err
	}
	if err := db.EndCheckpoint(context.WithoutCancel(ctx), service.pool, org, made, keep); err != nil {
		return item, made, err
	}
	if keep > 0 {
		tellSandboxNode(ctx, service.pool, org, item.NodeID) // The old ones go away there too.
	}
	made, err = db.GetSandboxSnapshot(ctx, service.pool, org, made.ID)
	return item, made, err
}

func (service SandboxService) CreateSandboxCheckpoint(ctx context.Context, request *paasv1.CreateSandboxCheckpointRequest) (*paasv1.CreateSandboxCheckpointResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	_, made, err := service.checkpoint(ctx, identity.OrganizationID, request.GetId(), request.GetLabel(), request.GetMetadata(), request.GetFilesOnly(), request.GetKeep())
	if err != nil {
		return nil, sandboxError("make a checkpoint", err)
	}
	return &paasv1.CreateSandboxCheckpointResponse{Checkpoint: checkpointToProto(made, made.ID)}, nil
}

func (service SandboxService) ListSandboxCheckpoints(ctx context.Context, request *paasv1.ListSandboxCheckpointsRequest) (*paasv1.ListSandboxCheckpointsResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("list the checkpoints", err)
	}
	all, err := db.ListCheckpoints(ctx, service.pool, identity.OrganizationID, item.ID)
	if err != nil {
		return nil, sandboxError("list the checkpoints", err)
	}
	out := &paasv1.ListSandboxCheckpointsResponse{}
	for _, one := range all {
		out.Checkpoints = append(out.Checkpoints, checkpointToProto(one, item.CheckpointID))
	}
	return out, nil
}

// restore sends a sandbox back, and waits until it runs.
func (service SandboxService) restore(ctx context.Context, org, id, checkpoint string) (db.Sandbox, db.SandboxSnapshot, error) {
	item, to, err := db.RestoreCheckpoint(ctx, service.pool, org, id, checkpoint)
	if err != nil {
		return item, to, err
	}
	tellSandboxNode(ctx, service.pool, org, item.NodeID)
	item, err = waitSandbox(ctx, service.pool, org, item.ID, db.SandboxCreating, sandboxStart)
	if err == nil && item.State != db.SandboxRunning {
		err = db.SandboxProblemf(db.SandboxStart, "the sandbox could not go back: it is %s. %s", item.State, item.StateMessage)
	}
	return item, to, err
}

func (service SandboxService) RestoreSandboxCheckpoint(ctx context.Context, request *paasv1.RestoreSandboxCheckpointRequest) (*paasv1.RestoreSandboxCheckpointResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, to, err := service.restore(ctx, identity.OrganizationID, request.GetId(), request.GetCheckpointId())
	if to.ID != "" {
		service.audit(ctx, identity, "restored", item, map[string]string{"checkpoint": to.ID, "label": to.Label})
	}
	if err != nil {
		return nil, sandboxError("go back to a checkpoint", err)
	}
	return &paasv1.RestoreSandboxCheckpointResponse{Sandbox: sandboxToProto(item)}, nil
}

func (service SandboxService) DeleteSandboxCheckpoint(ctx context.Context, request *paasv1.DeleteSandboxCheckpointRequest) (*paasv1.DeleteSandboxCheckpointResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	gone, err := db.DeleteCheckpoint(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("delete a checkpoint", err)
	}
	tellSandboxNode(ctx, service.pool, identity.OrganizationID, gone.NodeID)
	return &paasv1.DeleteSandboxCheckpointResponse{}, nil
}
