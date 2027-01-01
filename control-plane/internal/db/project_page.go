package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ProjectPage is what the page of a project shows, in one answer (#299).
type ProjectPage struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Environments []ProjectEnvironment `json:"environments"`
	Resources    []ProjectResource    `json:"resources"`
}

type ProjectEnvironment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	// Isolated: it has its own network. The others share the one of the project (#616).
	Isolated bool `json:"isolated"`
}

// ProjectResource is an application, a database, a Compose file or a scheduled job.
type ProjectResource struct {
	Kind          string     `json:"kind"` // app, database, compose, job
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	EnvironmentID string     `json:"environment_id"`
	Source        string     `json:"source"` // image, repository, engine or the app of a job
	FromGit       bool       `json:"from_git"`
	Status        string     `json:"status"`
	Domain        string     `json:"domain"`
	Address       string     `json:"address"` // without a domain, the port of its server
	Nodes         string     `json:"nodes"`
	ChangedAt     *time.Time `json:"changed_at"` // last deployment, last run of a job, or when a database was created; a Compose file does not keep it

	NodeAddress string `json:"-"`
	HostPort    int32  `json:"-"`
}

var projectResources = `
	SELECT 'app', w.id::text, w.name, w.environment_id::text,
	       COALESCE(NULLIF(w.git_url, ''), w.image_or_source), w.source_kind = 'git',
	       CASE WHEN ` + orphanedPredicate(2) + ` THEN 'orphaned' ELSE ` + shownStatusSQL + ` END,
	       COALESCE((SELECT hostname FROM domain_routes WHERE workload_id = w.id AND status = 'active' ORDER BY created_at LIMIT 1), ''),
	       COALESCE((SELECT STRING_AGG(DISTINCT n.name, ', ') FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
	                 WHERE wr.workload_id = w.id), ''),
	       COALESCE((SELECT MAX(created_at) FROM deployments WHERE workload_id = w.id), w.created_at),
	       COALESCE((SELECT address FROM nodes WHERE id = w.assigned_node_id), ''), COALESCE(w.host_port, 0)
	FROM workloads w WHERE w.project_id = $1::uuid
	UNION ALL
	SELECT 'database', m.id::text, m.name, m.environment_id::text, m.engine, FALSE, m.status, '', COALESCE(n.name, ''), m.created_at, '', 0
	FROM managed_databases m LEFT JOIN nodes n ON n.id = m.node_id WHERE m.project_id = $1::uuid
	UNION ALL
	SELECT 'compose', s.id::text, s.name, s.environment_id::text, s.git_url, TRUE, s.status,
	       COALESCE((SELECT MIN(value) FROM jsonb_each_text(s.domains)), ''), COALESCE(n.name, ''), NULL, '', 0
	FROM compose_stacks s LEFT JOIN nodes n ON n.id = s.assigned_node_id WHERE s.project_id = $1::uuid
	UNION ALL
	SELECT 'job', j.id::text, j.name, j.environment_id::text, COALESCE(w.name, j.image), FALSE, ` + jobStateSQL + `, '', COALESCE(n.name, ''), l.created_at, '', 0
	FROM scheduled_jobs j` + jobLastRunSQL + ` LEFT JOIN nodes n ON n.id = l.node_id LEFT JOIN workloads w ON w.id = j.workload_id WHERE j.project_id = $1::uuid`

func GetProjectPage(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (ProjectPage, error) {
	page := ProjectPage{ID: projectID}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The id comes from the address of the browser, so it may be anything.
		err := tx.QueryRow(ctx, `SELECT name FROM projects WHERE id::text = $1`, projectID).Scan(&page.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProjectNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text, name, slug, isolated FROM environments WHERE project_id = $1::uuid
			ORDER BY slug <> 'production', created_at, slug`, projectID)
		if err != nil {
			return err
		}
		page.Environments, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (e ProjectEnvironment, err error) {
			err = row.Scan(&e.ID, &e.Name, &e.Slug, &e.Isolated)
			return e, err
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT * FROM (`+projectResources+`
			) r(kind, id, name, environment_id, source, from_git, status, domain, nodes, changed_at, node_address, host_port)
			ORDER BY LOWER(name), kind, id`, projectID, DeleteOrphanAfter().Seconds())
		if err != nil {
			return err
		}
		page.Resources, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r ProjectResource, err error) {
			err = row.Scan(&r.Kind, &r.ID, &r.Name, &r.EnvironmentID, &r.Source, &r.FromGit, &r.Status, &r.Domain, &r.Nodes,
				&r.ChangedAt, &r.NodeAddress, &r.HostPort)
			return r, err
		})
		return err
	})
	if err != nil {
		return page, fmt.Errorf("project page: %w", err)
	}
	return page, nil
}
