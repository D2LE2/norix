package db

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AssistantResource is what an assistant sees of an app, a Compose app or a database. It has no secrets.
type AssistantResource struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	ProjectID     string `json:"-"`
	Project       string `json:"project"`
	EnvironmentID string `json:"-"`
	Environment   string `json:"environment"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
	Replicas      int32  `json:"replicas,omitempty"`
	Source        string `json:"source,omitempty"`
	Domain        string `json:"domain,omitempty"`
	Server        string `json:"server,omitempty"`
	ServerStatus  string `json:"server_status,omitempty"`
	// What it uses now, of the replica that uses most. Missing when nobody measured it: it is never a zero.
	CPUPercent    *float64 `json:"cpu_percent,omitempty"`
	MemoryMB      *int64   `json:"memory_mb,omitempty"`
	MemoryLimitMB *int64   `json:"memory_limit_mb,omitempty"`
	// What the panel can suggest to ask about an app. It is not for the assistant.
	CanScale    bool `json:"-"`
	CanSleep    bool `json:"-"`
	HasPrevious bool `json:"-"`
}

// ListAssistantResources lists everything that runs, in every project (#603).
func ListAssistantResources(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]AssistantResource, error) {
	return inTenant(ctx, pool, organizationID, func(tx pgx.Tx) ([]AssistantResource, error) {
		rows, err := tx.Query(ctx, `
			SELECT r.id::text, r.kind, r.name, p.id::text, p.name, COALESCE(e.id::text, ''), COALESCE(e.name, ''), r.status, r.error,
			       r.replicas, r.source, r.domain, COALESCE(n.name, ''), COALESCE(n.status, ''),
			       u.cpu, u.memory >> 20, NULLIF(u.memory_limit, 0) >> 20, r.can_scale, r.can_sleep, r.has_previous
			FROM (
				SELECT w.id, 'app' AS kind, w.name, w.project_id, w.environment_id,
				       CASE WHEN w.status = 'running' AND w.idle->>'state' IN ('asleep', 'waking', 'failed') THEN w.idle->>'state' ELSE w.status END AS status,
				       COALESCE(NULLIF(w.last_error, ''), w.idle->>'error', '') AS error, w.replica_count AS replicas,
				       COALESCE(NULLIF(w.git_url, ''), w.image_or_source) AS source, w.assigned_node_id AS node_id,
				       COALESCE((SELECT hostname FROM domain_routes WHERE workload_id = w.id AND status = 'active' ORDER BY created_at LIMIT 1), '') AS domain,
				       w.stack_id IS NULL AND w.idle_seconds = 0 AND jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) = 0 AS can_scale,
				       w.status = 'running' AND w.idle_seconds = 0 AND `+idleBlockedSQL+` = '' AS can_sleep,
				       (SELECT COUNT(*) FROM (SELECT 1 FROM workload_releases l WHERE l.workload_id = w.id LIMIT 2) two) = 2 AS has_previous
				FROM workloads w LEFT JOIN nodes n ON n.id = w.assigned_node_id
				UNION ALL
				SELECT id, 'compose', name, project_id, environment_id, status, message, 0, '', assigned_node_id, '', FALSE, FALSE, FALSE FROM compose_stacks WHERE status <> 'removed'
				UNION ALL
				SELECT id, 'database', name, project_id, environment_id, status, last_error, 0, engine, node_id, '', FALSE, FALSE, FALSE FROM managed_databases
			) r
			JOIN projects p ON p.id = r.project_id
			LEFT JOIN environments e ON e.id = r.environment_id
			LEFT JOIN nodes n ON n.id = r.node_id
			LEFT JOIN LATERAL (
				SELECT MAX(cpu_percent)::float8 AS cpu, MAX(memory_bytes) AS memory, MAX(memory_limit_bytes) AS memory_limit
				FROM (SELECT DISTINCT ON (replica_index) cpu_percent, memory_bytes, memory_limit_bytes FROM usage_samples s
				      WHERE (r.kind = 'app' AND s.workload_id = r.id OR r.kind = 'database' AND s.database_id = r.id)
				        AND s.ts > NOW() - make_interval(secs => $1) ORDER BY replica_index, ts DESC) last
			) u ON TRUE
			ORDER BY p.name, e.name, r.name, r.id`, usageNow.Seconds())
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[AssistantResource])
	})
}

// AssistantExample is an app that the page of the assistants can name in a question.
type AssistantExample struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Replicas int32  `json:"replicas"`
	Scale    bool   `json:"scale"`
	Sleep    bool   `json:"sleep"`
	Previous bool   `json:"previous"`
}

// ListAssistantExamples leaves out what an assistant could not find by its name, and what is being deleted.
func ListAssistantExamples(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]AssistantExample, error) {
	all, err := ListAssistantResources(ctx, pool, organizationID)
	if err != nil {
		return nil, err
	}
	same := map[string]int{}
	for _, item := range all {
		same[strings.ToLower(item.Name)]++
	}
	out := []AssistantExample{}
	for _, item := range all {
		if item.Kind == "app" && item.Status != "deleting" && same[strings.ToLower(item.Name)] == 1 {
			out = append(out, AssistantExample{item.Name, item.Status, item.Replicas, item.CanScale, item.CanSleep, item.HasPrevious})
		}
	}
	return out, nil
}
