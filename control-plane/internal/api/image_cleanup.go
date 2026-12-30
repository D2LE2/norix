package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

func desiredImageCleanup(ctx context.Context, pool *pgxpool.Pool, node db.Node) (*paasv1.DesiredImageCleanup, error) {
	item, err := db.PendingImageCleanup(ctx, pool, node.OrganizationID, node.ID)
	if err != nil || item == nil {
		return nil, err
	}
	out := &paasv1.DesiredImageCleanup{Id: item.ID, ListOnly: item.ListOnly}
	for _, image := range item.Images {
		out.Images = append(out.Images, image.Name)
	}
	return out, nil
}

// thisNode is the node of the credential. An agent cannot speak for another one.
func thisNode(ctx context.Context, nodeID string) (db.Node, error) {
	node, ok := NodeFromContext(ctx)
	if !ok {
		return node, connect.NewError(connect.CodeUnauthenticated, "node credential required")
	}
	if nodeID != "" && nodeID != node.ID {
		return node, connect.NewError(connect.CodePermissionDenied, "node_id does not match credential")
	}
	return node, nil
}

func (service AgentService) ImagesToKeep(ctx context.Context, request *paasv1.ImagesToKeepRequest) (*paasv1.ImagesToKeepResponse, error) {
	node, err := thisNode(ctx, request.GetNodeId())
	if err != nil {
		return nil, err
	}
	images, err := db.ListImagesToKeep(ctx, service.pool, node.OrganizationID, node.ID)
	if err != nil {
		return nil, internalError("list the images to keep", err)
	}
	low, _ := db.DiskLimits()
	return &paasv1.ImagesToKeepResponse{
		Automatic: images.Automatic, Keep: images.Keep, Built: images.Built, BuildCacheMb: images.BuildCacheMB, LowPercent: low,
	}, nil
}

func (service AgentService) ReportImageCleanup(ctx context.Context, request *paasv1.ReportImageCleanupRequest) (*paasv1.ReportImageCleanupResponse, error) {
	node, err := thisNode(ctx, request.GetNodeId())
	if err != nil {
		return nil, err
	}
	report := db.ImageCleanup{ID: request.GetId(), FreedBytes: request.GetFreedBytes(), Error: request.GetError()}
	for _, image := range request.GetImages() {
		report.Images = append(report.Images, db.NodeImage{Name: image.GetName(), SizeBytes: image.GetSizeBytes(), Removed: image.GetRemoved(), Error: image.GetError(), FreesBytes: image.GetFreesBytes()})
	}
	if err := db.ApplyImageCleanup(ctx, service.pool, node.OrganizationID, node.ID, report); err != nil {
		return nil, internalError("report the cleanup of images", err)
	}
	return &paasv1.ReportImageCleanupResponse{}, nil
}

// CleanNodeImages asks for the list, or removes the images of a list that the person saw (#732).
func (service AgentService) CleanNodeImages(ctx context.Context, request *paasv1.CleanNodeImagesRequest) (*paasv1.CleanNodeImagesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if request.GetListOnly() == (request.GetListId() != "") {
		return nil, invalidArgument("ask for the list with list_only, or remove its images with list_id")
	}
	item, err := db.StartImageCleanup(ctx, service.pool, identity.OrganizationID, request.GetNodeId(), request.GetListId(), db.AuditActor{UserID: identity.UserID, Email: identity.Email})
	switch {
	case errors.Is(err, db.ErrNodeNotFound):
		return nil, connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, db.ErrImageCleanupRefused):
		return nil, failedPrecondition(err.Error())
	case err != nil:
		return nil, internalError("start the cleanup of images", err)
	}
	return &paasv1.CleanNodeImagesResponse{Cleanup: imageCleanupToProto(item)}, nil
}

func (service AgentService) SetNodeImageCleanup(ctx context.Context, request *paasv1.SetNodeImageCleanupRequest) (*paasv1.SetNodeImageCleanupResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	err := db.SetImageCleanup(ctx, service.pool, identity.OrganizationID, request.GetNodeId(), request.GetAutomatic(), db.AuditActor{UserID: identity.UserID, Email: identity.Email})
	if errors.Is(err, db.ErrNodeNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err.Error())
	}
	if err != nil {
		return nil, internalError("set the cleanup of images", err)
	}
	node, err := db.GetNode(ctx, service.pool, identity.OrganizationID, request.GetNodeId())
	if err != nil {
		return nil, internalError("load the node", err)
	}
	return &paasv1.SetNodeImageCleanupResponse{Node: nodeToProto(node)}, nil
}

func (service AgentService) GetNodeImageCleanup(ctx context.Context, request *paasv1.GetNodeImageCleanupRequest) (*paasv1.GetNodeImageCleanupResponse, error) {
	if request.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	items, err := service.imageCleanups(ctx, "", request.GetId())
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, connect.NewError(connect.CodeNotFound, db.ErrImageCleanupNotFound.Error())
	}
	return &paasv1.GetNodeImageCleanupResponse{Cleanup: items[0]}, nil
}

func (service AgentService) ListNodeImageCleanups(ctx context.Context, request *paasv1.ListNodeImageCleanupsRequest) (*paasv1.ListNodeImageCleanupsResponse, error) {
	if request.GetNodeId() == "" {
		return nil, invalidArgument("node_id is required")
	}
	items, err := service.imageCleanups(ctx, request.GetNodeId(), "")
	return &paasv1.ListNodeImageCleanupsResponse{Cleanups: items}, err
}

func (service AgentService) imageCleanups(ctx context.Context, nodeID, id string) ([]*paasv1.ImageCleanup, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListImageCleanups(ctx, service.pool, identity.OrganizationID, nodeID, id)
	if err != nil {
		return nil, internalError("list the cleanups of images", err)
	}
	out := make([]*paasv1.ImageCleanup, 0, len(items))
	for _, item := range items {
		out = append(out, imageCleanupToProto(item))
	}
	return out, nil
}

func imageCleanupToProto(item db.ImageCleanup) *paasv1.ImageCleanup {
	out := &paasv1.ImageCleanup{
		Id: item.ID, NodeId: item.NodeID, Status: item.Status, ListOnly: item.ListOnly, Automatic: item.Automatic,
		FreedBytes: item.FreedBytes, Error: item.Error, CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
	}
	if item.FinishedAt != nil {
		out.FinishedAt = item.FinishedAt.UTC().Format(time.RFC3339)
	}
	for _, image := range item.Images {
		out.Images = append(out.Images, &paasv1.NodeImage{Name: image.Name, SizeBytes: image.SizeBytes, Removed: image.Removed, Error: image.Error, AppId: image.AppID, AppName: image.AppName, FreesBytes: image.FreesBytes})
	}
	return out
}
