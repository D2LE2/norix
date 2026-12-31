package api

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
)

func mountsToProto(mounts []db.SandboxMount) (out []*paasv1.SandboxMount) {
	for _, mount := range mounts {
		out = append(out, &paasv1.SandboxMount{Volume: mount.Name, Path: mount.Path})
	}
	return out
}

func mountsFromProto(mounts []*paasv1.SandboxMount) (out []db.SandboxMount) {
	for _, mount := range mounts {
		out = append(out, db.SandboxMount{Name: mount.GetVolume(), Path: mount.GetPath()})
	}
	return out
}

func volumeToProto(item db.SandboxVolume) *paasv1.SandboxVolume {
	return &paasv1.SandboxVolume{
		Id: item.ID, ProjectId: item.ProjectID, Name: item.Name, NodeName: item.NodeName, Tier: item.Tier, SizeMb: item.SizeMB,
		State: item.State, UsedBy: item.UsedBy, CreatedAt: item.CreatedAt.Unix(),
	}
}

// askForVolume sends an order for a volume to its node, and waits for it.
func (service SandboxService) askForVolume(ctx context.Context, item db.SandboxVolume, action string) error {
	stream, err := sandboxhub.Default.Open(item.NodeID, sandboxOperation{
		Op: "volume", Action: action, Volume: item.ID, SizeMB: item.SizeMB, Container: item.Tier != db.SandboxTierMicroVM, From: item.FromID,
	})
	if err != nil {
		return sandboxStreamError(err)
	}
	defer stream.Close()
	_, err = sandboxStream{stream, func() {}}.Outcome(ctx)
	return err
}

func (service SandboxService) CreateSandboxVolume(ctx context.Context, request *paasv1.CreateSandboxVolumeRequest) (*paasv1.CreateSandboxVolumeResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	size := max(request.GetSizeMb(), 1024)
	if request.GetFrom() != "" {
		all, err := db.ListSandboxVolumes(ctx, service.pool, org, request.GetProjectId())
		if err != nil {
			return nil, sandboxError("create a volume", err)
		}
		for _, it := range all {
			if it.ID == request.GetFrom() || it.Name == request.GetFrom() {
				size = it.SizeMB
			}
		}
	}
	gb := (int64(size) + 1023) / 1024
	if err := enforceProjectQuota(ctx, service.pool, org, request.GetProjectId(), db.QuotaDelta{AdditionalDiskGB: gb}); err != nil {
		return nil, err
	}
	made, err := db.AddSandboxVolume(ctx, service.pool, org, db.SandboxVolume{
		ProjectID: request.GetProjectId(), Name: request.GetName(), SizeMB: request.GetSizeMb(),
	}, request.GetIsolation(), request.GetFrom(), sandboxhub.Default.Nodes())
	if err != nil {
		return nil, sandboxError("create a volume", err)
	}
	// Who asked can go away: the node goes on.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sandboxCopyTime)
	defer cancel()
	if err := service.askForVolume(ctx, made, "create"); err != nil {
		ctx := context.WithoutCancel(ctx)
		// It has nothing yet. If its node does not answer, a person can delete it later.
		if undo := db.EndSandboxVolume(ctx, service.pool, org, made.ID, false); undo != nil {
			slog.Warn("a volume that was not made", "volume", made.ID, "error", undo)
		}
		if undo := service.askForVolume(ctx, made, "delete"); undo == nil {
			_ = db.ForgetSandboxVolume(ctx, service.pool, org, made.ID)
		}
		return nil, sandboxError("create a volume", err)
	}
	if err := db.EndSandboxVolume(ctx, service.pool, org, made.ID, true); err != nil {
		return nil, sandboxError("create a volume", err)
	}
	made.State = "ready"
	service.audit(ctx, identity, "volume_created", db.Sandbox{ID: made.ID, Name: made.Name, ProjectID: made.ProjectID}, map[string]string{"size_mb": fmt.Sprint(made.SizeMB), "node": made.NodeName})
	return &paasv1.CreateSandboxVolumeResponse{Volume: volumeToProto(made)}, nil
}

func (service SandboxService) ListSandboxVolumes(ctx context.Context, request *paasv1.ListSandboxVolumesRequest) (*paasv1.ListSandboxVolumesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxVolumes(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the volumes", err)
	}
	out := &paasv1.ListSandboxVolumesResponse{}
	for _, item := range items {
		out.Volumes = append(out.Volumes, volumeToProto(item))
	}
	return out, nil
}

func (service SandboxService) DeleteSandboxVolume(ctx context.Context, request *paasv1.DeleteSandboxVolumeRequest) (*paasv1.DeleteSandboxVolumeResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	gone, err := db.StartDeletingVolume(ctx, service.pool, org, request.GetId())
	if err == nil {
		err = service.askForVolume(ctx, gone, "delete")
	}
	if err == nil {
		err = db.ForgetSandboxVolume(ctx, service.pool, org, gone.ID)
	}
	if err != nil {
		return nil, sandboxError("delete a volume", err)
	}
	service.audit(ctx, identity, "volume_deleted", db.Sandbox{ID: gone.ID, Name: gone.Name, ProjectID: gone.ProjectID}, map[string]string{"node": gone.NodeName})
	return &paasv1.DeleteSandboxVolumeResponse{}, nil
}
