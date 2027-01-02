package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Project struct {
	ID             string
	OrganizationID string
	Name           string
	// Only in ListProjects.
	FailedWorkloads int32
}

func CreateProject(ctx context.Context, pool *pgxpool.Pool, organizationID, name string, actor AuditActor) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, fmt.Errorf("project name is required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Project{}, fmt.Errorf("begin project transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return Project{}, err
	}

	var defaultTeam string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM teams
		WHERE organization_id = $1::uuid AND is_default
		ORDER BY created_at LIMIT 1`, organizationID).Scan(&defaultTeam)
	if errors.Is(err, pgx.ErrNoRows) {
		defaultTeam, err = EnsureDefaultTeam(ctx, tx, organizationID, actor.UserID)
	}
	if err != nil {
		return Project{}, fmt.Errorf("default team for project: %w", err)
	}
	var project Project
	if err := tx.QueryRow(ctx, `
		INSERT INTO projects (organization_id, name, team_id)
		VALUES ($1::uuid, $2, $3::uuid)
		RETURNING id::text, organization_id::text, name`, organizationID, name, defaultTeam).Scan(&project.ID, &project.OrganizationID, &project.Name); err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	if _, err := EnsureDefaultProductionEnvironment(ctx, tx, organizationID, project.ID); err != nil {
		return Project{}, err
	}
	if err := writeAudit(ctx, tx, organizationID, "project.created", "project", project.ID, actor, map[string]string{"name": project.Name}); err != nil {
		return Project{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Project{}, fmt.Errorf("commit project: %w", err)
	}
	return project, nil
}

func ListProjects(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]Project, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin projects transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.organization_id::text, p.name,
		       (SELECT count(*)::int FROM workloads w WHERE w.project_id = p.id AND `+shownStatusSQL+` IN ('failed', 'not_waking'))
		FROM projects p ORDER BY p.created_at, p.name`)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()
	projects := make([]Project, 0)
	for rows.Next() {
		var project Project
		if err := rows.Scan(&project.ID, &project.OrganizationID, &project.Name, &project.FailedWorkloads); err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

// ErrProjectNotEmpty blocks the delete of a project that still owns containers.
var ErrProjectNotEmpty = errors.New("project is not empty")

// DeleteProject removes an empty project. The rows of its applications would go in cascade
// without anyone stopping their containers, so those must be deleted first (#293).
func DeleteProject(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete project transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	// Lock first, so nothing can be created in the project between the check and the delete.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1::uuid FOR UPDATE`, projectID); err != nil {
		return fmt.Errorf("lock project: %w", err)
	}
	var apps, stacks, databases, jobs, sandboxes, volumes, copies int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM workloads WHERE project_id = $1::uuid),
		       (SELECT count(*) FROM compose_stacks WHERE project_id = $1::uuid AND status <> 'removed'),
		       (SELECT count(*) FROM managed_databases WHERE project_id = $1::uuid),
		       (SELECT count(*) FROM scheduled_jobs WHERE project_id = $1::uuid),
		       (SELECT count(*) FROM sandboxes WHERE project_id = $1::uuid AND state NOT IN ('expired', 'deleted') AND prepared_for IS NULL),
		       (SELECT count(*) FROM sandbox_volumes WHERE project_id = $1::uuid),
		       (SELECT count(*) FROM sandbox_snapshots WHERE project_id = $1::uuid AND NOT internal AND NOT for_template AND NOT checkpoint)
		         + (SELECT count(DISTINCT name) FROM sandbox_templates WHERE project_id = $1::uuid)`, projectID,
	).Scan(&apps, &stacks, &databases, &jobs, &sandboxes, &volumes, &copies); err != nil {
		return fmt.Errorf("count project resources: %w", err)
	}
	if apps+stacks+databases+jobs > 0 {
		return fmt.Errorf("%w: delete its %d application(s), %d stack(s), %d database(s) and %d job(s) first, and wait until they are gone",
			ErrProjectNotEmpty, apps, stacks, databases, jobs)
	}
	if sandboxes+volumes+copies > 0 {
		return fmt.Errorf("%w: delete its %d sandbox(es), %d volume(s) of sandboxes, and %d copies and templates of sandboxes first", ErrProjectNotEmpty, sandboxes, volumes, copies)
	}
	command, err := tx.Exec(ctx, `DELETE FROM projects WHERE id = $1::uuid`, projectID)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if command.RowsAffected() == 0 {
		return fmt.Errorf("project not found")
	}
	if err := writeAudit(ctx, tx, organizationID, "project.deleted", "project", projectID, actor, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
