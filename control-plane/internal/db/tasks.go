package db

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Task is something that takes time: a deployment, a backup, a node that is being emptied… (#626).
// Nobody writes tasks down. They are read from the state that Norix already keeps, so the list cannot
// disagree with what really happens. Only the backup and the restore of the panel live in memory,
// because they run inside one request.
type Task struct {
	// ID is the same while the task lasts, and changes when it is done again.
	ID   string `json:"id"`
	Kind string `json:"kind"`   // deploy, move, delete, volume, volume_restore, database, replica, replica_switch, backup, restore, compose, compose_delete, job, drain, cleanup, domain, panel_backup, panel_restore
	Step string `json:"step"`   // what it does now, or why it failed
	Fail bool   `json:"failed"` // failed in the last day
	Name string `json:"name"`
	// TargetID is the application, database, node or domain. ProjectID is empty for the last two.
	TargetID  string    `json:"target_id"`
	ProjectID string    `json:"project_id"`
	Place     string    `json:"place"` // project / environment
	From      string    `json:"from"`
	To        string    `json:"to"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	Detail    string    `json:"detail"`
	StartedAt time.Time `json:"started_at"`
}

const taskColumns = `id, kind, step, fail, name, target_id, project_id, place, from_node, to_node, done, total, detail, started_at`

// Steps of an application: building, waiting (no node yet), node_offline, starting, checking, failed.
const appTasks = `
	SELECT CASE WHEN a.status = 'deleting' THEN 'delete:' || a.id ELSE 'app:' || COALESCE(a.build_id, a.deployment_id, a.id) END,
	       CASE WHEN a.status = 'deleting' THEN 'delete' WHEN a.moving_from <> '' AND a.busy > 0 THEN 'move' ELSE 'deploy' END,
	       CASE WHEN a.status = 'deleting' THEN 'deleting'
	            WHEN a.status = 'building' THEN 'building'
	            WHEN a.busy = 0 AND a.checking = 0 THEN 'failed'
	            WHEN a.unplaced > 0 THEN 'waiting'
	            WHEN a.offline > 0 THEN 'node_offline'
	            WHEN a.busy > 0 THEN 'starting'
	            ELSE 'checking' END,
	       a.status NOT IN ('deleting', 'building') AND a.busy = 0 AND a.checking = 0,
	       a.name, a.id, a.project_id, a.place, a.moving_from, a.moving_to, a.ready, a.total,
	       CASE WHEN a.status = 'failed' THEN a.last_error ELSE '' END, a.started_at
	FROM (
		SELECT w.id::text AS id, w.name, w.status, w.last_error, w.project_id::text AS project_id,
		       p.name || ' / ' || e.name AS place, d.id::text AS deployment_id,
		       CASE WHEN b.created_at > COALESCE(d.created_at, '-infinity') THEN b.id::text END AS build_id,
		       COALESCE(GREATEST(d.created_at, b.created_at), w.created_at) AS started_at,
		       r.*
		FROM workloads w
		JOIN projects p ON p.id = w.project_id
		JOIN environments e ON e.id = w.environment_id
		LEFT JOIN LATERAL (SELECT id, created_at FROM deployments WHERE workload_id = w.id ORDER BY created_at DESC LIMIT 1) d ON TRUE
		LEFT JOIN LATERAL (SELECT id, created_at FROM builds WHERE workload_id = w.id ORDER BY created_at DESC LIMIT 1) b ON TRUE
		CROSS JOIN LATERAL (
			SELECT COUNT(*)::int AS total,
			       COUNT(*) FILTER (WHERE wr.status = 'running')::int AS ready,
			       COUNT(*) FILTER (WHERE busy.yes)::int AS busy,
			       -- A new version that does not answer yet. Later it is a problem of the application, not a task.
			       COUNT(*) FILTER (WHERE wr.status = 'unready' AND d.created_at > NOW() - INTERVAL '5 minutes')::int AS checking,
			       COUNT(*) FILTER (WHERE busy.yes AND wr.assigned_node_id IS NULL)::int AS unplaced,
			       COUNT(*) FILTER (WHERE n.status <> 'online')::int AS offline,
			       -- A deployment may also choose another node: it is a move when the previous one is leaving.
			       COALESCE(MAX(old.name) FILTER (WHERE busy.yes), '') AS moving_from,
			       COALESCE(MAX(n.name) FILTER (WHERE busy.yes AND old.name IS NOT NULL), '') AS moving_to
			FROM workload_replicas wr
			CROSS JOIN LATERAL (SELECT wr.desired_action = 'run' AND wr.status NOT IN ('running', 'unready') AS yes) busy
			LEFT JOIN nodes n ON n.id = wr.assigned_node_id
			LEFT JOIN LATERAL (
				SELECT o.name FROM replica_leftovers l JOIN nodes o ON o.id = l.node_id
				WHERE l.replica_id = wr.id AND l.node_id <> wr.assigned_node_id AND (o.draining OR o.status <> 'online')
				LIMIT 1
			) old ON TRUE
			WHERE wr.workload_id = w.id
		) r
	) a
	WHERE (a.status = 'deleting' AND a.offline = 0)
	   OR a.status = 'building'
	   OR (a.status <> 'deleting' AND (a.busy > 0 OR a.checking > 0
	       OR (a.status = 'failed' AND a.started_at > NOW() - INTERVAL '1 day')))`

const databaseTasks = `
	SELECT 'database:' || m.id, 'database', CASE WHEN m.status = 'failed' THEN 'failed' ELSE 'starting' END, m.status = 'failed',
	       m.name, m.id::text, m.project_id::text, p.name, '', '', 0, 0, '', m.created_at
	FROM managed_databases m JOIN projects p ON p.id = m.project_id
	WHERE m.status = 'provisioning' OR (m.status = 'failed' AND m.created_at > NOW() - INTERVAL '1 day')
	UNION ALL
	SELECT 'operation:' || o.id, o.kind, CASE o.status WHEN 'failed' THEN 'failed' WHEN 'pending' THEN 'waiting' ELSE 'running' END,
	       o.status = 'failed', m.name, m.id::text, m.project_id::text, p.name, '', '', 0, 0, o.error, o.created_at
	FROM (
		SELECT DISTINCT ON (database_id, kind) * FROM managed_database_operations ORDER BY database_id, kind, created_at DESC
	) o
	JOIN managed_databases m ON m.id = o.database_id JOIN projects p ON p.id = m.project_id
	WHERE o.status IN ('pending', 'running') OR (o.status = 'failed' AND o.finished_at > NOW() - INTERVAL '1 day')`

// The first copy of a replica, and the change of the main database (#738).
const replicaTasks = `
	SELECT CASE WHEN r.status = 'creating' THEN 'replica:' ELSE 'replica_switch:' END || r.id, CASE WHEN r.status = 'creating' THEN 'replica' ELSE 'replica_switch' END,
	       CASE WHEN r.status = 'ready' THEN 'failed' WHEN r.status = 'creating' THEN 'copying' WHEN r.status = 'promoting' THEN 'starting' ELSE 'stopping' END, r.status = 'ready',
	       m.name, m.id::text, m.project_id::text, p.name, o.name, n.name, 0, 0, r.switch_error, COALESCE(r.switch_at, r.created_at)
	FROM managed_database_replicas r JOIN managed_databases m ON m.id = r.database_id JOIN projects p ON p.id = m.project_id
	JOIN nodes n ON n.id = r.node_id JOIN nodes o ON o.id = m.node_id
	WHERE r.status IN ('creating', 'stopping_primary', 'promoting') OR (r.status = 'ready' AND r.switch_error <> '' AND r.switch_at > NOW() - INTERVAL '1 day')`

const volumeTasks = `
	SELECT 'volume_restore:' || o.id, 'volume_restore', CASE WHEN o.status = 'failed' THEN 'failed' WHEN o.status <> 'waiting' THEN 'restoring' WHEN o.safety_id IS NULL THEN 'stopping' ELSE 'saving' END,
	       o.status = 'failed', w.name, w.id::text, w.project_id::text, p.name || ' / ' || e.name, '', '', 0, 0, CASE WHEN o.status = 'failed' THEN o.error ELSE o.volume END, o.created_at
	FROM (SELECT DISTINCT ON (workload_id) * FROM volume_operations WHERE kind = 'restore' ORDER BY workload_id, created_at DESC) o
	JOIN workloads w ON w.id = o.workload_id JOIN projects p ON p.id = w.project_id JOIN environments e ON e.id = w.environment_id
	WHERE o.status IN ('waiting', 'pending', 'running') OR (o.status = 'failed' AND o.finished_at > NOW() - INTERVAL '1 day')
	UNION ALL
	SELECT 'volume:' || v.id, 'volume', v.op, FALSE,
	       w.name, w.id::text, w.project_id::text, p.name || ' / ' || e.name, '', '', 0, 0, v.name, v.at
	FROM (
		SELECT id AS workload_id, volume_pending_op->>'id' AS id, volume_pending_op->>'op' AS op, volume_pending_op->>'name' AS name, updated_at AS at
		FROM workloads WHERE volume_pending_op->>'id' <> ''
		UNION ALL
		SELECT workload_id, id::text, kind, volume, created_at FROM volume_operations WHERE kind = 'backup' AND status IN ('pending', 'running')
	) v
	JOIN workloads w ON w.id = v.workload_id JOIN projects p ON p.id = w.project_id JOIN environments e ON e.id = w.environment_id`

// A Compose file starts and stops as a whole. Its generation changes with each deployment.
const composeTasks = `
	SELECT 'compose:' || s.id || ':' || s.desired_generation, CASE WHEN s.desired_action = 'down' THEN 'compose_delete' ELSE 'compose' END,
	       CASE WHEN s.status = 'failed' THEN 'failed' WHEN n.id IS NULL THEN 'waiting' WHEN n.status <> 'online' THEN 'node_offline'
	            WHEN s.desired_action = 'down' THEN 'deleting' ELSE 'starting' END,
	       s.status = 'failed', s.name, s.id::text, s.project_id::text, p.name, '', '', 0, 0,
	       CASE WHEN s.status = 'failed' THEN s.message ELSE '' END, s.updated_at
	FROM compose_stacks s JOIN projects p ON p.id = s.project_id LEFT JOIN nodes n ON n.id = s.assigned_node_id
	WHERE s.status IN ('pending', 'deploying', 'removing') OR (s.status = 'failed' AND s.updated_at > NOW() - INTERVAL '1 day')`

// Only the runs that a person asked for (#482): the ones of the schedule come and go by themselves.
const jobTasks = `
	SELECT 'job:' || r.id, 'job', CASE WHEN r.status = 'failed' THEN 'failed' WHEN r.node_id IS NULL OR r.not_before > NOW() THEN 'waiting' WHEN r.status = 'pending' THEN 'starting' ELSE 'running' END,
	       r.status = 'failed', j.name, j.id::text, j.project_id::text, p.name || ' / ' || e.name, '', '', 0, 0, r.error, r.created_at
	FROM (SELECT DISTINCT ON (job_id) * FROM job_runs WHERE scheduled_at IS NULL ORDER BY job_id, created_at DESC) r
	JOIN scheduled_jobs j ON j.id = r.job_id JOIN projects p ON p.id = j.project_id JOIN environments e ON e.id = j.environment_id
	WHERE r.status IN ('pending', 'running') OR (r.status = 'failed' AND r.reason <> 'replaced' AND r.finished_at > NOW() - INTERVAL '1 day')`

// Only new domains: a deployment publishes the others again, and that is not news.
const domainTasks = `
	SELECT 'domain:' || d.id, 'domain', CASE WHEN d.status = 'failed' THEN 'failed' ELSE 'checking' END, d.status = 'failed',
	       d.hostname, d.id::text, '', w.name, '', '', 0, 0, d.last_error, d.created_at
	FROM domain_routes d JOIN workloads w ON w.id = d.workload_id
	WHERE (d.status IN ('pending', 'provisioning') AND d.created_at > NOW() - INTERVAL '15 minutes')
	   OR (d.status = 'failed' AND d.created_at > NOW() - INTERVAL '1 day')`

// A node that is being emptied. Applications with volumes and databases stay: their data is there (#16).
const drainTasks = `
	SELECT 'drain:' || n.id, 'drain',
	       CASE WHEN x.leaving = 0 THEN 'stays' WHEN NOT x.elsewhere THEN 'no_node' ELSE 'moving' END,
	       x.leaving = 0 OR NOT x.elsewhere,
	       n.name, n.id::text, '', '', '', '', 0, x.leaving, x.stay, n.updated_at
	FROM nodes n
	CROSS JOIN LATERAL (
		SELECT (SELECT COUNT(DISTINCT id)::int FROM (
		          SELECT w.id FROM workload_replicas wr JOIN workloads w ON w.id = wr.workload_id
		          WHERE wr.assigned_node_id = n.id AND ` + hasContainer + `
		            AND jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) = 0
		          UNION ALL SELECT workload_id FROM replica_leftovers WHERE node_id = n.id) moving) AS leaving,
		       (SELECT COALESCE(STRING_AGG(name, ', ' ORDER BY name), '') FROM (
		          SELECT w.name FROM workloads w
		          WHERE jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) > 0
		            AND EXISTS (SELECT 1 FROM workload_replicas wr WHERE wr.workload_id = w.id AND wr.assigned_node_id = n.id AND ` + hasContainer + `)
		          UNION ALL SELECT s.name FROM compose_stacks s WHERE s.assigned_node_id = n.id AND s.status <> 'removed' AND s.desired_action IN ('up', 'stop')
		          UNION ALL SELECT m.name || ' (replica)' FROM managed_database_replicas r JOIN managed_databases m ON m.id = r.database_id
		            WHERE r.node_id = n.id AND r.status NOT IN ('removing', 'old_primary')
		          UNION ALL SELECT m.name FROM managed_databases m WHERE m.node_id = n.id) fixed) AS stay,
		       EXISTS (SELECT 1 FROM nodes o WHERE o.id <> n.id AND o.status = 'online' AND NOT o.cordoned AND NOT o.draining
		          AND NOT (o.is_local AND NOT o.docker_socket AND NOT o.containerd_socket)) AS elsewhere
	) x
	WHERE n.draining AND (x.leaving > 0 OR x.stay <> '')`

// A cleanup of images that a person asked for. The list alone is not news (#732).
const cleanupTasks = `
	SELECT 'cleanup:' || c.id, 'cleanup', CASE WHEN c.status = 'failed' THEN 'failed' WHEN n.status <> 'online' THEN 'node_offline' ELSE 'cleaning' END,
	       c.status = 'failed', n.name, n.id::text, '', '', '', '', 0, 0, c.error, c.created_at
	FROM (SELECT DISTINCT ON (node_id) * FROM image_cleanups WHERE NOT list_only AND NOT automatic ORDER BY node_id, created_at DESC) c
	JOIN nodes n ON n.id = c.node_id
	WHERE c.status = 'pending' OR (c.status = 'failed' AND c.finished_at > NOW() - INTERVAL '1 day')`

// ListTasks returns what is running now and what failed in the last day, newest first.
func ListTasks(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]Task, error) {
	tasks := panelTasks.list(tenantID)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT * FROM (`+strings.Join([]string{appTasks, databaseTasks, replicaTasks, volumeTasks, composeTasks, jobTasks, domainTasks, drainTasks, cleanupTasks}, "\nUNION ALL\n")+`
		) t(`+taskColumns+`) ORDER BY started_at DESC, id LIMIT 100`)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Task, error) {
		var t Task
		err := row.Scan(&t.ID, &t.Kind, &t.Step, &t.Fail, &t.Name, &t.TargetID, &t.ProjectID, &t.Place, &t.From, &t.To,
			&t.Done, &t.Total, &t.Detail, &t.StartedAt)
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return append(tasks, found...), nil
}

// panelTasks are the backups and restores of the panel itself. They end with this process.
var panelTasks panelTaskList

type panelTaskList struct {
	mu    sync.Mutex
	items map[string][]Task // by organization
}

// start shows a task until the function that it returns is called with its result.
func (list *panelTaskList) start(tenantID, kind string) func(error) {
	list.mu.Lock()
	defer list.mu.Unlock()
	if list.items == nil {
		list.items = map[string][]Task{}
	}
	task := Task{ID: fmt.Sprintf("%s:%d", kind, time.Now().UnixNano()), Kind: kind, Step: "running", StartedAt: time.Now()}
	// The new attempt replaces the one that failed.
	kept := slices.DeleteFunc(list.items[tenantID], func(t Task) bool { return t.Fail && t.Kind == kind })
	list.items[tenantID] = append(kept, task)
	return func(err error) {
		list.mu.Lock()
		defer list.mu.Unlock()
		list.items[tenantID] = slices.DeleteFunc(list.items[tenantID], func(t Task) bool { return t.ID == task.ID })
		if err != nil {
			task.Fail, task.Step, task.Detail = true, "failed", err.Error()
			list.items[tenantID] = append(list.items[tenantID], task)
		}
	}
}

func (list *panelTaskList) list(tenantID string) []Task {
	list.mu.Lock()
	defer list.mu.Unlock()
	tasks := []Task{}
	for _, task := range list.items[tenantID] {
		if !task.Fail || time.Since(task.StartedAt) < 24*time.Hour {
			tasks = append(tasks, task)
		}
	}
	return tasks
}
