package db

import (
	"context"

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
}

// ListAssistantResources lists everything that runs, in every project (#603).
func ListAssistantResources(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]AssistantResource, error) {
	return inTenant(ctx, pool, organizationID, func(tx pgx.Tx) ([]AssistantResource, error) {
		rows, err := tx.Query(ctx, `
			SELECT r.id::text, r.kind, r.name, p.id::text, p.name, COALESCE(e.id::text, ''), COALESCE(e.name, ''), r.status, r.error,
			       r.replicas, r.source, r.domain, COALESCE(n.name, ''), COALESCE(n.status, '')
			FROM (
				SELECT w.id, 'app' AS kind, w.name, w.project_id, w.environment_id,
				       CASE WHEN w.status = 'running' AND w.idle->>'state' IN ('asleep', 'waking', 'failed') THEN w.idle->>'state' ELSE w.status END AS status,
				       COALESCE(NULLIF(w.last_error, ''), w.idle->>'error', '') AS error, w.replica_count AS replicas,
				       COALESCE(NULLIF(w.git_url, ''), w.image_or_source) AS source, w.assigned_node_id AS node_id,
				       COALESCE((SELECT hostname FROM domain_routes WHERE workload_id = w.id AND status = 'active' ORDER BY created_at LIMIT 1), '') AS domain
				FROM workloads w
				UNION ALL
				SELECT id, 'compose', name, project_id, environment_id, status, message, 0, '', assigned_node_id, '' FROM compose_stacks WHERE status <> 'removed'
				UNION ALL
				SELECT id, 'database', name, project_id, environment_id, status, last_error, 0, engine, node_id, '' FROM managed_databases
			) r
			JOIN projects p ON p.id = r.project_id
			LEFT JOIN environments e ON e.id = r.environment_id
			LEFT JOIN nodes n ON n.id = r.node_id
			ORDER BY p.name, e.name, r.name, r.id`)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[AssistantResource])
	})
}
