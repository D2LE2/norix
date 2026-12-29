package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxEnvironmentsPerProject = 32

var ErrEnvironmentInvalid = errors.New("invalid environment")
var ErrEnvironmentNotFound = errors.New("environment not found")
var ErrEnvironmentInUse = errors.New("environment has applications, Compose apps or databases")

var environmentSlugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// Environment is a deployment stage within a project (#223).
type Environment struct {
	ID        string
	ProjectID string
	Name      string
	Slug      string
	Isolated  bool
	CreatedAt time.Time
}

func invalidEnvironment(msg string) error {
	return fmt.Errorf("%w: %s", ErrEnvironmentInvalid, msg)
}

// NormalizeEnvironmentSlug derives a URL-safe slug from a display name.
func NormalizeEnvironmentSlug(nameOrSlug string) string {
	s := strings.ToLower(strings.TrimSpace(nameOrSlug))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s, "-")
	if s == "" {
		return "environment"
	}
	if len(s) > 64 {
		s = s[:64]
		s = strings.TrimRight(s, "-")
	}
	return s
}

func validateEnvironmentSlug(slug string) error {
	if !environmentSlugPattern.MatchString(slug) {
		return invalidEnvironment("slug must be 1–64 lower-case letters, digits, or dashes")
	}
	return nil
}

func validateEnvironmentName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return invalidEnvironment("name is required")
	}
	if len(name) > 128 {
		return invalidEnvironment("name must be at most 128 characters")
	}
	return nil
}

// EnsureDefaultProductionEnvironment creates slug production for a project if missing.
func EnsureDefaultProductionEnvironment(ctx context.Context, tx pgx.Tx, organizationID, projectID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO environments (organization_id, project_id, name, slug, isolated)
		VALUES ($1::uuid, $2::uuid, 'Production', 'production', FALSE)
		ON CONFLICT (project_id, slug) DO UPDATE SET name = EXCLUDED.name
		RETURNING id::text`, organizationID, projectID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("default environment: %w", err)
	}
	return id, nil
}

// ResolveWorkloadEnvironmentID picks explicit id, slug lookup, or default production.
func ResolveWorkloadEnvironmentID(ctx context.Context, tx pgx.Tx, projectID, environmentID, environmentSlug string) (string, error) {
	environmentID = strings.TrimSpace(environmentID)
	environmentSlug = strings.TrimSpace(environmentSlug)
	if environmentID != "" {
		var ok bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM environments WHERE id = $1::uuid AND project_id = $2::uuid
			)`, environmentID, projectID).Scan(&ok); err != nil {
			return "", err
		}
		if !ok {
			return "", invalidEnvironment("environment does not belong to project")
		}
		return environmentID, nil
	}
	if environmentSlug != "" {
		slug := NormalizeEnvironmentSlug(environmentSlug)
		var id string
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM environments WHERE project_id = $1::uuid AND slug = $2`, projectID, slug).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", invalidEnvironment("environment slug not found")
		}
		if err != nil {
			return "", err
		}
		return id, nil
	}
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id::text FROM environments WHERE project_id = $1::uuid AND slug = 'production'`, projectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalidEnvironment("project has no default production environment")
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

// checkSharedName rejects a name that another environment uses, when both share the network of the
// project: the two apps would have the same internal name (#616).
func checkSharedName(ctx context.Context, tx pgx.Tx, projectID, environmentID, workloadID, name string) error {
	var taken bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM environments mine
			JOIN environments e ON e.project_id = mine.project_id AND e.id <> mine.id AND NOT e.isolated
			JOIN workloads w ON w.environment_id = e.id AND w.name = $4 AND w.id::text <> $3
			WHERE mine.id = $2::uuid AND mine.project_id = $1::uuid AND NOT mine.isolated)`,
		projectID, environmentID, workloadID, name).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return invalidEnvironment("another environment that shares its network with this one has an application with this name")
	}
	return nil
}

func ListEnvironments(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID string) ([]Environment, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, project_id::text, name, slug, isolated, created_at
		FROM environments
		WHERE project_id = $1::uuid
		ORDER BY created_at, slug`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list environments: %w", err)
	}
	defer rows.Close()
	out := make([]Environment, 0)
	for rows.Next() {
		var item Environment
		if err := rows.Scan(&item.ID, &item.ProjectID, &item.Name, &item.Slug, &item.Isolated, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func CreateEnvironment(ctx context.Context, pool *pgxpool.Pool, organizationID string, projectID, name, slug string, actor AuditActor) (Environment, error) {
	if err := validateEnvironmentName(name); err != nil {
		return Environment{}, err
	}
	slug = NormalizeEnvironmentSlug(slug)
	if slug == "" || slug == "environment" {
		slug = NormalizeEnvironmentSlug(name)
	}
	if err := validateEnvironmentSlug(slug); err != nil {
		return Environment{}, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Environment{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return Environment{}, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1::uuid)`, projectID).Scan(&exists); err != nil {
		return Environment{}, err
	}
	if !exists {
		return Environment{}, ErrEnvironmentNotFound
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM environments WHERE project_id = $1::uuid`, projectID).Scan(&count); err != nil {
		return Environment{}, err
	}
	if count >= maxEnvironmentsPerProject {
		return Environment{}, invalidEnvironment(fmt.Sprintf("at most %d environments per project", maxEnvironmentsPerProject))
	}
	var item Environment
	err = tx.QueryRow(ctx, `
		INSERT INTO environments (organization_id, project_id, name, slug)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING id::text, project_id::text, name, slug, isolated, created_at`,
		organizationID, projectID, strings.TrimSpace(name), slug,
	).Scan(&item.ID, &item.ProjectID, &item.Name, &item.Slug, &item.Isolated, &item.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "environments_project_id_slug_key") {
			return Environment{}, invalidEnvironment("slug already exists in this project")
		}
		return Environment{}, fmt.Errorf("create environment: %w", err)
	}
	if err := writeAudit(ctx, tx, organizationID, "environment.created", "environment", item.ID, actor, map[string]string{
		"project": projectID,
		"slug":    item.Slug,
	}); err != nil {
		return Environment{}, err
	}
	return item, tx.Commit(ctx)
}

func UpdateEnvironment(ctx context.Context, pool *pgxpool.Pool, organizationID, id, name, slug string, actor AuditActor) (Environment, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Environment{}, invalidEnvironment("id is required")
	}
	if err := validateEnvironmentName(name); err != nil {
		return Environment{}, err
	}
	slug = NormalizeEnvironmentSlug(slug)
	if slug == "" {
		slug = NormalizeEnvironmentSlug(name)
	}
	if err := validateEnvironmentSlug(slug); err != nil {
		return Environment{}, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Environment{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return Environment{}, err
	}
	var item Environment
	err = tx.QueryRow(ctx, `
		UPDATE environments SET name = $2, slug = $3
		WHERE id = $1::uuid
		RETURNING id::text, project_id::text, name, slug, isolated, created_at`,
		id, strings.TrimSpace(name), slug,
	).Scan(&item.ID, &item.ProjectID, &item.Name, &item.Slug, &item.Isolated, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Environment{}, ErrEnvironmentNotFound
	}
	if err != nil {
		if strings.Contains(err.Error(), "environments_project_id_slug_key") {
			return Environment{}, invalidEnvironment("slug already exists in this project")
		}
		return Environment{}, fmt.Errorf("update environment: %w", err)
	}
	if err := writeAudit(ctx, tx, organizationID, "environment.updated", "environment", item.ID, actor, map[string]string{
		"slug": item.Slug,
	}); err != nil {
		return Environment{}, err
	}
	return item, tx.Commit(ctx)
}

func DeleteEnvironment(ctx context.Context, pool *pgxpool.Pool, organizationID, id string, actor AuditActor) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalidEnvironment("id is required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	var projectID string
	if err := tx.QueryRow(ctx, `SELECT project_id::text FROM environments WHERE id = $1::uuid`, id).Scan(&projectID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEnvironmentNotFound
		}
		return err
	}
	var inUse int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM workloads WHERE environment_id = $1::uuid)
		     + (SELECT count(*) FROM compose_stacks WHERE environment_id = $1::uuid)
		     + (SELECT count(*) FROM managed_databases WHERE environment_id = $1::uuid)
		     + (SELECT count(*) FROM scheduled_jobs WHERE environment_id = $1::uuid)`, id).Scan(&inUse); err != nil {
		return err
	}
	if inUse > 0 {
		return fmt.Errorf("%w: delete them first", ErrEnvironmentInUse)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM environments WHERE id = $1::uuid`, id)
	if err != nil {
		return fmt.Errorf("delete environment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrEnvironmentNotFound
	}
	if err := writeAudit(ctx, tx, organizationID, "environment.deleted", "environment", id, actor, map[string]string{
		"project": projectID,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PreviewEnvironment is where the previews of a project live: the code of a pull request does not share a
// network with the apps that are in use (#327).
func PreviewEnvironment(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (id string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// An environment from before 1.0.0 shares the network of Production, also with this name (#678).
		for n := 1; ; n++ {
			name, slug := "Previews", "previews"
			if n > 1 {
				name, slug = fmt.Sprintf("Previews %d", n), fmt.Sprintf("previews-%d", n)
			}
			err := tx.QueryRow(ctx, `
				INSERT INTO environments (organization_id, project_id, name, slug, isolated) VALUES ($1::uuid, $2::uuid, $3, $4, TRUE)
				ON CONFLICT (project_id, slug) DO UPDATE SET slug = EXCLUDED.slug WHERE environments.isolated RETURNING id::text`,
				tenantID, projectID, name, slug).Scan(&id)
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
	})
	return id, err
}
