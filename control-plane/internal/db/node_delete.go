package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNodeHasActiveWorkloads is returned when DeleteNode is blocked by assigned replicas/stacks.
var ErrNodeHasActiveWorkloads = errors.New("node still has assigned workloads; drain or stop them first")

// ErrCannotDeleteLocalNode is returned when attempting to remove the embedded local node.
var ErrCannotDeleteLocalNode = errors.New("cannot delete the local control-plane node")

// CountBlockingAssignmentsOnNode returns how many workload replicas / compose stacks
// still need this node before it can be removed (#221).
func CountBlockingAssignmentsOnNode(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (int, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}

	var replicaCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM workload_replicas wr
		JOIN workloads w ON w.id = wr.workload_id
		WHERE wr.assigned_node_id = $1::uuid
		  AND w.status <> 'deleting'
		  AND (
			wr.desired_action IN ('run', 'stop')
			OR (wr.desired_action = 'none' AND wr.status IN ('running', 'deploying', 'unready', 'stopping'))
		  )`, nodeID).Scan(&replicaCount); err != nil {
		return 0, fmt.Errorf("count assigned replicas: %w", err)
	}

	var stackCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM compose_stacks
		WHERE assigned_node_id = $1::uuid
		  AND status NOT IN ('removed')
		  AND desired_action IN ('up', 'stop')`, nodeID).Scan(&stackCount); err != nil {
		return 0, fmt.Errorf("count assigned compose stacks: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return replicaCount + stackCount, nil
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

	var replicaCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM workload_replicas wr
		JOIN workloads w ON w.id = wr.workload_id
		WHERE wr.assigned_node_id = $1::uuid
		  AND w.status <> 'deleting'
		  AND (
			wr.desired_action IN ('run', 'stop')
			OR (wr.desired_action = 'none' AND wr.status IN ('running', 'deploying', 'unready', 'stopping'))
		  )`, nodeID).Scan(&replicaCount); err != nil {
		return fmt.Errorf("count assigned replicas: %w", err)
	}
	var stackCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM compose_stacks
		WHERE assigned_node_id = $1::uuid
		  AND status NOT IN ('removed')
		  AND desired_action IN ('up', 'stop')`, nodeID).Scan(&stackCount); err != nil {
		return fmt.Errorf("count assigned compose stacks: %w", err)
	}
	// The old copies of a drain still answer until the new ones work (#578). A node that is gone cannot
	// confirm anything, so it does not wait.
	var leavingCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int
		FROM replica_leftovers l JOIN nodes n ON n.id = l.node_id
		WHERE l.node_id = $1::uuid AND n.status = 'online'`, nodeID).Scan(&leavingCount); err != nil {
		return fmt.Errorf("count replicas that are leaving: %w", err)
	}
	if active := replicaCount + stackCount + leavingCount; active > 0 {
		return fmt.Errorf("%w (%d assignment(s))", ErrNodeHasActiveWorkloads, active)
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
