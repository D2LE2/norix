package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNodeHasActiveWorkloads is returned when DeleteNode is blocked by what the node still runs.
var ErrNodeHasActiveWorkloads = errors.New("node still has assigned workloads")

// ErrCannotDeleteLocalNode is returned when attempting to remove the embedded local node.
var ErrCannotDeleteLocalNode = errors.New("cannot delete the local control-plane node")

// assignedToNode returns the names of what still needs the node: applications, stacks, databases and sandboxes (#221, #345, #401).
// An old copy of a drain counts until the new one works (#578). What is being deleted counts only while the
// node can still confirm it.
func assignedToNode(ctx context.Context, tx pgx.Tx, nodeID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT w.name FROM workload_replicas wr JOIN workloads w ON w.id = wr.workload_id
		WHERE wr.assigned_node_id = $1::uuid
		  AND w.status <> 'deleting'
		  AND (
			wr.desired_action IN ('run', 'stop')
			OR (wr.desired_action = 'none' AND wr.status IN ('running', 'deploying', 'unready', 'stopping'))
		  )
		UNION
		SELECT name FROM compose_stacks
		WHERE assigned_node_id = $1::uuid AND status <> 'removed' AND desired_action IN ('up', 'stop')
		UNION
		SELECT d.name FROM managed_databases d JOIN nodes n ON n.id = d.node_id
		WHERE d.node_id = $1::uuid AND (d.status <> 'deleting' OR n.status = 'online')
		UNION
		SELECT d.name || ' (replica)' FROM managed_database_replicas r JOIN managed_databases d ON d.id = r.database_id JOIN nodes n ON n.id = r.node_id
		WHERE r.node_id = $1::uuid AND NOT r.stopped AND (r.status NOT IN ('removing', 'old_primary') OR n.status = 'online')
		UNION
		SELECT w.name FROM replica_leftovers l JOIN workloads w ON w.id = l.workload_id JOIN nodes n ON n.id = l.node_id
		WHERE l.node_id = $1::uuid AND n.status = 'online'
		UNION
		SELECT 'sandbox ' || name FROM sandboxes
		WHERE node_id = $1::uuid AND state NOT IN ('expired', 'deleted') AND expires_at > NOW()
		UNION
		SELECT 'volume ' || v.name FROM sandbox_volumes v JOIN nodes n ON n.id = v.node_id WHERE v.node_id = $1::uuid AND n.status = 'online'
		ORDER BY 1`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list what the node runs: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// AssignedToNode returns the names of what has to leave the node before it can be removed.
func AssignedToNode(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) ([]string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	return assignedToNode(ctx, tx, nodeID)
}

// DeleteNode hard-deletes a remote node after confirming no active assignments (#221).
// RLS applies via WithTenant. Audit event: node.deleted.
func DeleteNode(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete node: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}

	var isLocal bool
	var name string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(is_local, false), name
		FROM nodes
		WHERE id = $1::uuid AND organization_id = $2::uuid
		FOR UPDATE`, nodeID, organizationID).Scan(&isLocal, &name)
	if err != nil {
		return fmt.Errorf("node not found")
	}
	if isLocal {
		return ErrCannotDeleteLocalNode
	}

	names, err := assignedToNode(ctx, tx, nodeID)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("%w: %s", ErrNodeHasActiveWorkloads, strings.Join(names, ", "))
	}
	// Nobody else can confirm these deletes once the node is gone.
	if _, err := tx.Exec(ctx, `DELETE FROM managed_databases WHERE node_id = $1::uuid AND status = 'deleting'`, nodeID); err != nil {
		return fmt.Errorf("delete the databases of the node: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		DELETE FROM nodes
		WHERE id = $1::uuid AND organization_id = $2::uuid AND COALESCE(is_local, false) = false`,
		nodeID, organizationID)
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("node not found")
	}
	if err := writeAudit(ctx, tx, organizationID, "node.deleted", "node", nodeID, actor, map[string]string{
		"name": name,
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete node: %w", err)
	}
	return nil
}
