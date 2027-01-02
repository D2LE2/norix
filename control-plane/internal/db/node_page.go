package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NodeResource is something that has to leave a node before the node can be removed (#301).
type NodeResource struct {
	Kind      string `json:"kind"` // app, database, compose
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Replicas  int    `json:"replicas"`  // on this node
	MemoryMB  int64  `json:"memory_mb"` // the most that they can use here; 0 when it has no limit that Norix knows
	Stays     bool   `json:"stays"`     // its data is on this node, so Norix does not move it
}

// ListNodeResources has the same rules as assignedToNode: with an empty list, the node can be removed.
func ListNodeResources(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) ([]NodeResource, error) {
	out := []NodeResource{}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The id comes from the address of the browser, so it may be anything.
		rows, err := tx.Query(ctx, `
			SELECT 'app', w.id::text, w.project_id::text, w.name, `+shownStatusSQL+`, COUNT(*)::int,
			       CASE WHEN w.status = 'running' AND w.idle->>'state' = 'asleep' THEN 0 ELSE w.memory_limit_mb * COUNT(*) END,
			       jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) > 0
			FROM (
				SELECT workload_id FROM workload_replicas
				WHERE assigned_node_id::text = $1
				  AND (desired_action IN ('run', 'stop')
				    OR (desired_action = 'none' AND status IN ('running', 'deploying', 'unready', 'stopping')))
				UNION ALL
				SELECT l.workload_id FROM replica_leftovers l JOIN nodes n ON n.id = l.node_id
				WHERE l.node_id::text = $1 AND n.status = 'online'
			) here JOIN workloads w ON w.id = here.workload_id
			WHERE w.status <> 'deleting'
			GROUP BY w.id
			UNION ALL
			SELECT 'database', d.id::text, COALESCE(d.project_id::text, ''), d.name, d.status, 1, d.memory_limit_mb, TRUE
			FROM managed_databases d JOIN nodes n ON n.id = d.node_id
			WHERE d.node_id::text = $1 AND (d.status <> 'deleting' OR n.status = 'online')
			UNION ALL
			SELECT 'compose', id::text, project_id::text, name, status, 1, 0, TRUE
			FROM compose_stacks WHERE assigned_node_id::text = $1 AND status <> 'removed' AND desired_action IN ('up', 'stop')
			ORDER BY 4, 1, 2`, nodeID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (r NodeResource, err error) {
			err = row.Scan(&r.Kind, &r.ID, &r.ProjectID, &r.Name, &r.Status, &r.Replicas, &r.MemoryMB, &r.Stays)
			return r, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list what the node runs: %w", err)
	}
	return out, nil
}
