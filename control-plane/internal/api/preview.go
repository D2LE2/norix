package api

import (
	"context"
	"errors"
	"os"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PreviewService struct {
	pool *pgxpool.Pool
}

func NewPreviewService(pool *pgxpool.Pool) PreviewService {
	return PreviewService{pool: pool}
}

func previewToProto(item db.PRPreview) *paasv1.PRPreview {
	return &paasv1.PRPreview{
		Id:              item.ID,
		ProjectId:       item.ProjectID,
		Repo:            item.Repo,
		PrNumber:        item.PRNumber,
		Status:          item.Status,
		PreviewUrl:      item.PreviewURL,
		GithubCommentId: item.GithubCommentID,
		CreatedAt:       item.CreatedAt.Unix(),
		AppId:           item.AppID,
		ExpiresAt:       item.ExpiresAt.Unix(),
		PullUrl:         item.PullURL,
	}
}

func (service PreviewService) ListPreviews(ctx context.Context, request *paasv1.ListPreviewsRequest) (*paasv1.ListPreviewsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListPRPreviews(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, internalError("list previews", err)
	}
	connected, err := db.GitPreviewsOn(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, internalError("list previews", err)
	}
	out := make([]*paasv1.PRPreview, 0, len(items))
	for _, item := range items {
		out = append(out, previewToProto(item))
	}
	return &paasv1.ListPreviewsResponse{
		Previews: out, OrganizationId: identity.OrganizationID, Configured: connected || previewsConfigured(identity.OrganizationID),
	}, nil
}

// previewsConfigured says if the webhook of GitHub creates previews in this organization.
func previewsConfigured(organizationID string) bool {
	return os.Getenv("NORIX_GITHUB_WEBHOOK_SECRET") != "" && os.Getenv("NORIX_PREVIEW_PROJECT_ID") != "" &&
		strings.TrimSpace(os.Getenv("NORIX_PREVIEW_ORG_ID")) == organizationID
}

func (service PreviewService) UpsertPreview(ctx context.Context, request *paasv1.UpsertPreviewRequest) (*paasv1.UpsertPreviewResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	preview := request.GetPreview()
	if preview == nil {
		return nil, invalidArgument("preview is required")
	}
	if preview.GetStatus() == "destroyed" {
		// Before the quota check: an organization over its quota must be able to free previews.
		stored, err := db.DestroyPRPreview(ctx, service.pool, identity.OrganizationID, preview.GetProjectId(),
			preview.GetRepo(), preview.GetPrNumber(), db.AuditActor{UserID: identity.UserID, Email: identity.Email})
		if errors.Is(err, db.ErrPreviewNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err.Error())
		}
		if err != nil {
			if strings.Contains(err.Error(), "are required") {
				return nil, invalidArgument(err.Error())
			}
			return nil, internalError("destroy preview", err)
		}
		return &paasv1.UpsertPreviewResponse{Preview: previewToProto(stored)}, nil
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, preview.GetProjectId(), db.QuotaDelta{
		AdditionalPreviews: 1,
	}); err != nil {
		return nil, err
	}
	previewURL := preview.GetPreviewUrl()
	if previewURL == "" {
		// Best-effort public URL when callers omit it.
		previewURL = db.PreviewPublicURL(db.PreviewHostname(preview.GetRepo(), preview.GetPrNumber()))
	}
	stored, err := db.UpsertPRPreview(ctx, service.pool, identity.OrganizationID, db.PRPreview{
		ID:              preview.GetId(),
		ProjectID:       preview.GetProjectId(),
		Repo:            preview.GetRepo(),
		PRNumber:        preview.GetPrNumber(),
		Status:          preview.GetStatus(),
		PreviewURL:      previewURL,
		GithubCommentID: preview.GetGithubCommentId(),
		TTLSeconds:      86400,
	})
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("upsert preview", err)
	}
	return &paasv1.UpsertPreviewResponse{Preview: previewToProto(stored)}, nil
}
