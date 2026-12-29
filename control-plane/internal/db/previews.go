package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PRPreview struct {
	ID              string
	OrganizationID  string
	ProjectID       string
	Repo            string
	PRNumber        int32
	Status          string
	PreviewURL      string
	GithubCommentID int64
	TTLSeconds      int32
	ExpiresAt       time.Time
	CreatedAt       time.Time
	// AppID is set only by ListPRPreviews.
	AppID string
	// PullURL is empty for the ones of the webhook of NORIX_GITHUB_WEBHOOK_SECRET: they are in github.com.
	PullURL string
}

func ListPRPreviews(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) ([]PRPreview, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	query := `
		SELECT id::text, organization_id::text, project_id::text, repo, pr_number, status,
		       preview_url, github_comment_id, ttl_seconds, expires_at, created_at, pull_url
		FROM pr_previews WHERE organization_id = $1::uuid`
	args := []any{tenantID}
	if projectID != "" {
		query += ` AND project_id = $2::uuid`
		args = append(args, projectID)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PRPreview, 0)
	for rows.Next() {
		var item PRPreview
		if err := rows.Scan(
			&item.ID, &item.OrganizationID, &item.ProjectID, &item.Repo, &item.PRNumber, &item.Status,
			&item.PreviewURL, &item.GithubCommentID, &item.TTLSeconds, &item.ExpiresAt, &item.CreatedAt, &item.PullURL,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := addPreviewApps(ctx, tx, out); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

func addPreviewApps(ctx context.Context, tx pgx.Tx, previews []PRPreview) error {
	names := make([]string, 0, len(previews))
	for _, item := range previews {
		names = append(names, PreviewWorkloadName(item.Repo, item.PRNumber))
	}
	rows, err := tx.Query(ctx, `
		SELECT project_id::text || '/' || name, id::text FROM workloads
		WHERE name = ANY($1) AND status <> 'deleting'`, names)
	if err != nil {
		return err
	}
	defer rows.Close()
	apps := map[string]string{}
	for rows.Next() {
		var key, id string
		if err := rows.Scan(&key, &id); err != nil {
			return err
		}
		apps[key] = id
	}
	for i, item := range previews {
		previews[i].AppID = apps[item.ProjectID+"/"+names[i]]
	}
	return rows.Err()
}

func UpsertPRPreview(ctx context.Context, pool *pgxpool.Pool, tenantID string, preview PRPreview) (PRPreview, error) {
	preview.Repo = strings.TrimSpace(preview.Repo)
	if preview.ProjectID == "" || preview.Repo == "" || preview.PRNumber <= 0 {
		return PRPreview{}, fmt.Errorf("project, repo and pr_number are required")
	}
	if preview.Status == "" {
		preview.Status = "pending"
	}
	if preview.TTLSeconds <= 0 {
		preview.TTLSeconds = 86400
	}
	if preview.TTLSeconds < 60 {
		preview.TTLSeconds = 60
	}
	if preview.TTLSeconds > 604800 {
		preview.TTLSeconds = 604800
	}
	expiresAt := time.Now().UTC().Add(time.Duration(preview.TTLSeconds) * time.Second)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return PRPreview{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return PRPreview{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO pr_previews (organization_id, project_id, repo, pr_number, status, preview_url, github_comment_id, ttl_seconds, expires_at, pull_url)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (organization_id, repo, pr_number) DO UPDATE SET
			status = EXCLUDED.status,
			preview_url = EXCLUDED.preview_url,
			-- 0 is "not known here": the next message changes the same comment (#350).
			github_comment_id = COALESCE(NULLIF(EXCLUDED.github_comment_id, 0), pr_previews.github_comment_id),
			ttl_seconds = EXCLUDED.ttl_seconds,
			pull_url = EXCLUDED.pull_url,
			expires_at = CASE
				WHEN pr_previews.status IN ('destroyed', 'failed') THEN EXCLUDED.expires_at
				WHEN EXCLUDED.status IN ('pending', 'building') THEN EXCLUDED.expires_at
				ELSE pr_previews.expires_at
			END,
			updated_at = NOW()
		RETURNING id::text, organization_id::text, project_id::text, repo, pr_number, status,
		          preview_url, github_comment_id, ttl_seconds, expires_at, created_at, pull_url`,
		tenantID, preview.ProjectID, preview.Repo, preview.PRNumber, preview.Status, preview.PreviewURL, preview.GithubCommentID,
		preview.TTLSeconds, expiresAt, preview.PullURL,
	).Scan(
		&preview.ID, &preview.OrganizationID, &preview.ProjectID, &preview.Repo, &preview.PRNumber, &preview.Status,
		&preview.PreviewURL, &preview.GithubCommentID, &preview.TTLSeconds, &preview.ExpiresAt, &preview.CreatedAt, &preview.PullURL,
	)
	if err != nil {
		return PRPreview{}, fmt.Errorf("upsert preview: %w", err)
	}
	return preview, tx.Commit(ctx)
}

// ErrPreviewNotFound is returned when there is neither a preview nor its application.
var ErrPreviewNotFound = errors.New("preview not found")

// DestroyPRPreview marks the preview as destroyed and starts the delete of its application, both
// or none: a preview shown as destroyed must not leave its container running (#292).
func DestroyPRPreview(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, repo string, prNumber int32, actor AuditActor) (PRPreview, error) {
	repo = strings.TrimSpace(repo)
	if projectID == "" || repo == "" || prNumber <= 0 {
		return PRPreview{}, fmt.Errorf("project, repo and pr_number are required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return PRPreview{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return PRPreview{}, err
	}
	var preview PRPreview
	err = tx.QueryRow(ctx, `
		UPDATE pr_previews SET status = 'destroyed', preview_url = '', updated_at = NOW()
		WHERE organization_id = $1::uuid AND project_id = $2::uuid AND repo = $3 AND pr_number = $4
		RETURNING id::text, organization_id::text, project_id::text, repo, pr_number, status,
		          preview_url, github_comment_id, ttl_seconds, expires_at, created_at, pull_url`,
		tenantID, projectID, repo, prNumber,
	).Scan(
		&preview.ID, &preview.OrganizationID, &preview.ProjectID, &preview.Repo, &preview.PRNumber, &preview.Status,
		&preview.PreviewURL, &preview.GithubCommentID, &preview.TTLSeconds, &preview.ExpiresAt, &preview.CreatedAt, &preview.PullURL,
	)
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return PRPreview{}, fmt.Errorf("destroy preview: %w", err)
	}
	workloadID, err := markPreviewWorkloadDeleting(ctx, tx, tenantID, projectID, repo, prNumber)
	if err != nil {
		return PRPreview{}, err
	}
	if !found && workloadID == "" {
		return PRPreview{}, ErrPreviewNotFound
	}
	if err := writeAudit(ctx, tx, tenantID, "preview.destroyed", "preview", preview.ID, actor, map[string]string{
		"repo": repo, "pr": fmt.Sprint(prNumber), "workload_id": workloadID,
	}); err != nil {
		return PRPreview{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PRPreview{}, err
	}
	_, _ = PurgeDeletingWorkloads(ctx, pool, tenantID)
	return preview, nil
}

// markPreviewWorkloadDeleting returns "" when the preview has no live application.
func markPreviewWorkloadDeleting(ctx context.Context, tx pgx.Tx, tenantID, projectID, repo string, prNumber int32) (string, error) {
	workloadID, name, err := findPreviewWorkload(ctx, tx, projectID, repo, prNumber)
	if err == nil && workloadID != "" {
		err = markWorkloadDeleting(ctx, tx, tenantID, workloadID)
	}
	if err != nil {
		return "", fmt.Errorf("delete preview application %s: %w", name, err)
	}
	return workloadID, nil
}

// GCExpiredPRPreviews marks ready/building/pending previews past expires_at as destroyed
// and deletes their applications (#21).
func GCExpiredPRPreviews(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `
		UPDATE pr_previews
		SET status = 'destroyed', updated_at = NOW()
		WHERE organization_id = $1::uuid
		  AND expires_at < NOW()
		  AND status IN ('pending', 'building', 'ready')
		RETURNING project_id::text, repo, pr_number`,
		tenantID,
	)
	if err != nil {
		return 0, fmt.Errorf("gc previews: %w", err)
	}
	type expired struct {
		projectID string
		repo      string
		pr        int32
	}
	var items []expired
	for rows.Next() {
		var item expired
		if err := rows.Scan(&item.projectID, &item.repo, &item.pr); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, item := range items {
		if _, err := markPreviewWorkloadDeleting(ctx, tx, tenantID, item.projectID, item.repo, item.pr); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int64(len(items)), nil
}
