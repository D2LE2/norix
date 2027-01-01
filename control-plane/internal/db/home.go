package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Home is what the first page of the panel shows, in one answer (#297). Before, the page asked for the
// applications of every project, one by one, every five seconds.
type Home struct {
	Projects    []HomeProject    `json:"projects"`
	Attention   []HomeAttention  `json:"attention"`
	Deployments []HomeDeployment `json:"deployments"`
}

type HomeProject struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Environments int    `json:"environments"`
	Resources    int    `json:"resources"` // applications, Compose files, databases and jobs
	Failing      int    `json:"failing"`
	Busy         int    `json:"busy"`
	Running      int    `json:"running"`
}

// HomeAttention is something that a person has to look at.
type HomeAttention struct {
	Kind      string    `json:"kind"` // app, unready, asleep (it does not wake up), compose, compose_part, domain, database, backup, job, panel_backup, node, panel_server
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Detail    string    `json:"detail"`
	Answers   bool      `json:"answers"` // the previous version of the application still works (#576)
	Since     time.Time `json:"since"`
}

type HomeDeployment struct {
	ID         string    `json:"id"`
	WorkloadID string    `json:"workload_id"`
	ProjectID  string    `json:"project_id"`
	Name       string    `json:"name"`
	Place      string    `json:"place"`
	Status     string    `json:"status"`
	At         time.Time `json:"at"`
}

// An app without visits that did not wake up with the last one (#357).
const notWaking = `(status = 'running' AND COALESCE(idle->>'state', '') = 'failed')`

var homeProjects = `
	SELECT p.id::text, p.name,
	       (SELECT COUNT(*)::int FROM environments e WHERE e.project_id = p.id),
	       w.total + m.total + s.total + jobs.total, w.failing + m.failing + s.failing + jobs.failing, w.busy + m.busy + s.busy, w.running + m.running + s.running + jobs.total - jobs.failing - jobs.paused
	FROM projects p
	CROSS JOIN LATERAL (
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE status IN ('failed', 'unready') OR ` + notWaking + `)::int AS failing,
		       COUNT(*) FILTER (WHERE status IN ('building', 'deploying'))::int AS busy,
		       COUNT(*) FILTER (WHERE status = 'running' AND NOT ` + notWaking + `)::int AS running
		FROM workloads WHERE project_id = p.id AND status <> 'deleting'
	) w
	CROSS JOIN LATERAL (
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE status = 'failed')::int AS failing,
		       COUNT(*) FILTER (WHERE status IN ('provisioning', 'backing_up', 'restoring'))::int AS busy,
		       COUNT(*) FILTER (WHERE status = 'ready')::int AS running
		FROM managed_databases WHERE project_id = p.id AND status <> 'deleting'
	) m
	CROSS JOIN LATERAL (
		SELECT COUNT(*)::int AS total,
		       COUNT(*) FILTER (WHERE status IN ('failed', 'degraded'))::int AS failing,
		       COUNT(*) FILTER (WHERE status IN ('pending', 'deploying'))::int AS busy,
		       COUNT(*) FILTER (WHERE status = 'running')::int AS running
		FROM compose_stacks WHERE project_id = p.id AND status <> 'removing'
	) s
	CROSS JOIN LATERAL (
		SELECT COUNT(*)::int AS total, COUNT(*) FILTER (WHERE state = 'failed')::int AS failing, COUNT(*) FILTER (WHERE state = 'paused')::int AS paused
		FROM (SELECT ` + jobStateSQL + ` AS state FROM scheduled_jobs j` + jobLastRunSQL + ` WHERE j.project_id = p.id) x
	) jobs
	ORDER BY LOWER(p.name), p.id`

var homeAttention = `
	SELECT * FROM (
		SELECT CASE WHEN w.status = 'failed' THEN 'app' ELSE 'unready' END, w.id::text, w.project_id::text, w.name,
		       CASE WHEN w.status = 'failed' THEN w.last_error ELSE '' END,
		       EXISTS (SELECT 1 FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
		               WHERE wr.workload_id = w.id AND wr.ready AND wr.container_id <> '' AND n.status = 'online'),
		       w.updated_at, 1
		FROM workloads w WHERE w.status IN ('failed', 'unready')
		UNION ALL
		SELECT 'asleep', id::text, project_id::text, name, idle->>'error', FALSE, to_timestamp((idle->>'since')::bigint), 1
		FROM workloads WHERE ` + notWaking + `
		UNION ALL
		SELECT CASE WHEN status = 'failed' THEN 'compose' ELSE 'compose_part' END, id::text, project_id::text, name, message, FALSE, updated_at, 1
		FROM compose_stacks WHERE status IN ('failed', 'degraded')
		UNION ALL
		SELECT 'domain', d.id::text, '', d.hostname, d.last_error, FALSE, d.updated_at, 2
		FROM domain_routes d WHERE d.status = 'failed'
		UNION ALL
		SELECT 'database', id::text, project_id::text, name, '', FALSE, updated_at, 1
		FROM managed_databases WHERE status = 'failed'
		UNION ALL
		SELECT 'backup', m.id::text, m.project_id::text, m.name, o.error, FALSE, o.finished_at, 3
		FROM managed_databases m
		JOIN LATERAL (SELECT status, error, COALESCE(finished_at, created_at) AS finished_at FROM managed_database_operations
		              WHERE database_id = m.id AND kind = 'backup' ORDER BY created_at DESC LIMIT 1) o ON o.status = 'failed'
		UNION ALL
		SELECT 'job', j.id::text, j.project_id::text, j.name, l.error, FALSE, l.finished_at, 1
		FROM scheduled_jobs j` + jobLastRunSQL + ` WHERE ` + jobStateSQL + ` = 'failed'
		UNION ALL
		SELECT 'panel_backup', b.id::text, '', '', b.message, FALSE, b.created_at, 3
		FROM (SELECT * FROM backups ORDER BY created_at DESC LIMIT 1) b WHERE b.status = 'failed'
		UNION ALL
		SELECT 'node', n.id::text, '', n.name, '', FALSE, COALESCE(n.last_seen_at, n.created_at), 0
		FROM nodes n WHERE n.status = 'offline' AND NOT n.is_local
	) a(kind, id, project_id, name, detail, answers, since, position)
	ORDER BY position, since DESC LIMIT 20`

const homeDeployments = `
	SELECT d.id::text, w.id::text, w.project_id::text, w.name, p.name || ' / ' || e.name,
	       -- A newer deployment of the same application took its place before it ended.
	       CASE WHEN d.status IN ('pending', 'deploying') AND EXISTS (
	           SELECT 1 FROM deployments newer WHERE newer.workload_id = d.workload_id AND newer.created_at > d.created_at)
	           THEN 'replaced' ELSE d.status END, d.created_at
	FROM (SELECT * FROM deployments ORDER BY created_at DESC LIMIT 6) d
	JOIN workloads w ON w.id = d.workload_id JOIN projects p ON p.id = w.project_id JOIN environments e ON e.id = w.environment_id
	ORDER BY d.created_at DESC`

func GetHome(ctx context.Context, pool *pgxpool.Pool, tenantID string) (Home, error) {
	home := Home{}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return home, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return home, err
	}
	rows, err := tx.Query(ctx, homeProjects)
	if err != nil {
		return home, fmt.Errorf("home projects: %w", err)
	}
	home.Projects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (p HomeProject, err error) {
		err = row.Scan(&p.ID, &p.Name, &p.Environments, &p.Resources, &p.Failing, &p.Busy, &p.Running)
		return p, err
	})
	if err != nil {
		return home, fmt.Errorf("home projects: %w", err)
	}
	rows, err = tx.Query(ctx, homeAttention)
	if err != nil {
		return home, fmt.Errorf("home attention: %w", err)
	}
	home.Attention, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (a HomeAttention, err error) {
		var position int
		err = row.Scan(&a.Kind, &a.ID, &a.ProjectID, &a.Name, &a.Detail, &a.Answers, &a.Since, &position)
		return a, err
	})
	if err != nil {
		return home, fmt.Errorf("home attention: %w", err)
	}
	if HostedMode() {
		nodes, err := panelServerNodes(ctx, tx)
		if err != nil {
			return home, err
		}
		for _, node := range nodes {
			if node.Things > 0 {
				home.Attention = append(home.Attention, HomeAttention{Kind: "panel_server", ID: node.ID, Name: node.Name, Since: time.Now()})
			}
		}
	}
	rows, err = tx.Query(ctx, homeDeployments)
	if err != nil {
		return home, fmt.Errorf("home deployments: %w", err)
	}
	home.Deployments, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d HomeDeployment, err error) {
		err = row.Scan(&d.ID, &d.WorkloadID, &d.ProjectID, &d.Name, &d.Place, &d.Status, &d.At)
		return d, err
	})
	if err != nil {
		return home, fmt.Errorf("home deployments: %w", err)
	}
	return home, nil
}
