package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// A replica can leave a node whose container still runs: the node was down, a deploy chose another one,
// or the application scaled down. replica_leftovers remembers those containers until their node confirms
// that they are gone (#501). Norix only removes what is in the table, never a container it doesn't know:
// after a database restore, that would delete healthy applications.

// hasContainer is true while replica wr may have a container on its node.
const hasContainer = `(wr.assigned_node_id IS NOT NULL AND NOT (wr.status = 'stopped' AND wr.container_id = ''))`

const insertLeftovers = `
	INSERT INTO replica_leftovers (organization_id, workload_id, replica_id, node_id, host_port, generation)
	SELECT wr.organization_id, wr.workload_id, wr.id, wr.assigned_node_id, COALESCE(wr.host_port, 0), wr.desired_generation
	FROM workload_replicas wr
	WHERE ` + hasContainer + ` AND %s
	  AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.id = wr.assigned_node_id AND ` + idleLocalNode + `)
	ON CONFLICT (replica_id, node_id) DO UPDATE SET
		host_port = EXCLUDED.host_port, generation = EXCLUDED.generation, created_at = NOW()`

// rememberMove must run before the update that assigns replicaID to nodeID.
func rememberMove(ctx context.Context, tx pgx.Tx, replicaID, nodeID string) error {
	if _, err := tx.Exec(ctx, fmt.Sprintf(insertLeftovers, `wr.id = $1::uuid AND wr.assigned_node_id <> $2::uuid`),
		replicaID, nodeID); err != nil {
		return fmt.Errorf("remember the previous node: %w", err)
	}
	// Back on a node it had left: the container there belongs to the replica again.
	if _, err := tx.Exec(ctx, `DELETE FROM replica_leftovers WHERE replica_id = $1::uuid AND node_id = $2::uuid`,
		replicaID, nodeID); err != nil {
		return fmt.Errorf("forget the previous node: %w", err)
	}
	return nil
}

// rememberScaleDown must run before the replicas from index count on are deleted.
func rememberScaleDown(ctx context.Context, tx pgx.Tx, workloadID string, count int32) error {
	if _, err := tx.Exec(ctx, fmt.Sprintf(insertLeftovers, `wr.workload_id = $1::uuid AND wr.replica_index >= $2`),
		workloadID, count); err != nil {
		return fmt.Errorf("remember removed replicas: %w", err)
	}
	return nil
}

// listLeftoversForNode returns the removals a node has to do. The old copy of a replica that moved stays
// until the new one runs, so a move that fails does not leave the application without any copy.
func listLeftoversForNode(ctx context.Context, tx pgx.Tx, nodeID string) ([]DesiredWorkload, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.replica_id::text, l.workload_id::text, w.project_id::text, w.name, w.image_or_source,
		       COALESCE(NULLIF(w.runtime, ''), 'container'), l.host_port, w.container_port, l.generation
		FROM replica_leftovers l
		JOIN workloads w ON w.id = l.workload_id
		LEFT JOIN workload_replicas wr ON wr.id = l.replica_id
		WHERE l.node_id = $1::uuid
		  AND (wr.id IS NULL OR w.status = 'deleting' OR wr.status IN ('running', 'stopped'))
		ORDER BY l.created_at, l.replica_id`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list leftovers: %w", err)
	}
	defer rows.Close()
	var out []DesiredWorkload
	for rows.Next() {
		item := DesiredWorkload{
			Action: "stop", KeepContainer: false, UpdateStrategy: "recreate", VolumeMountsJSON: "[]", ProbeSpecJSON: "{}",
		}
		if err := rows.Scan(&item.ID, &item.WorkloadID, &item.ProjectID, &item.Name, &item.Image,
			&item.Runtime, &item.HostPort, &item.ContainerPort, &item.DesiredGeneration); err != nil {
			return nil, fmt.Errorf("scan leftover: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// reportOfLeftover handles the report of a node about a replica that is not assigned to it. It returns
// false for a replica of that node, which follows the normal path.
func reportOfLeftover(ctx context.Context, tx pgx.Tx, nodeID string, item ObservedWorkload) (bool, error) {
	var current bool
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(assigned_node_id = $2::uuid, FALSE) FROM workload_replicas WHERE id = $1::uuid`,
		item.ID, nodeID).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("find the node of replica %s: %w", item.ID, err)
	}
	if current {
		return false, nil
	}
	moved := err == nil
	var known bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM replica_leftovers WHERE replica_id = $1::uuid AND node_id = $2::uuid)`,
		item.ID, nodeID).Scan(&known); err != nil {
		return false, fmt.Errorf("find leftover %s: %w", item.ID, err)
	}
	// "stopped" with a container is a Stop, which keeps it.
	if known && item.Status == "stopped" && item.ContainerID == "" {
		if _, err := tx.Exec(ctx, `
			DELETE FROM replica_leftovers WHERE replica_id = $1::uuid AND node_id = $2::uuid AND generation = $3`,
			item.ID, nodeID, item.ObservedGeneration); err != nil {
			return false, fmt.Errorf("confirm leftover %s: %w", item.ID, err)
		}
	}
	// Neither: an old agent can still report with the id of the workload.
	return moved || known, nil
}
