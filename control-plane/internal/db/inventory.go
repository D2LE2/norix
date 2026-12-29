package db

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ObservedReplica is a container found on a node by label scan (#315).
type ObservedReplica struct {
	ReplicaID    string
	State        string
	ContainerID  string
	Generation   int64
	RestartCount int32
}

// NodeInventory is one versioned view of the containers of a node.
type NodeInventory struct {
	BootID   string
	Sequence int64
	Replicas []ObservedReplica
}

// inventoryVersion is what the control plane remembers about the inventories of a node.
type inventoryVersion struct {
	bootID   string
	sequence int64
	retired  []string
}

// How many replaced boot ids to remember. A late heartbeat outlives a few agent restarts at most.
const maxRetiredBoots = 8

// advance returns the version after accepting inv, or false when inv is obsolete.
// Boot ids are random, so they are never compared by order: a boot is old once replaced.
func (v inventoryVersion) advance(inv NodeInventory) (inventoryVersion, bool) {
	if inv.BootID == "" {
		return v, false
	}
	if inv.BootID == v.bootID {
		if inv.Sequence <= v.sequence {
			return v, false
		}
		v.sequence = inv.Sequence
		return v, true
	}
	if slices.Contains(v.retired, inv.BootID) {
		return v, false
	}
	retired := slices.Clone(v.retired)
	if v.bootID != "" {
		retired = append(retired, v.bootID)
	}
	if extra := len(retired) - maxRetiredBoots; extra > 0 {
		retired = retired[extra:]
	}
	return inventoryVersion{bootID: inv.BootID, sequence: inv.Sequence, retired: retired}, true
}

// AdoptNodeInventory records what already runs on the node (#315, I3).
//
// It writes observed columns only. It must never change desired_generation or desired_action:
// that would turn a control-plane restart into a redeploy. It returns false when the inventory
// was obsolete and ignored.
func AdoptNodeInventory(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string, inv NodeInventory) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return false, err
	}
	var stored inventoryVersion
	// The row lock serializes concurrent heartbeats of the same node.
	if err := tx.QueryRow(ctx, `
		SELECT inventory_boot_id, inventory_sequence, inventory_retired_boots
		FROM nodes WHERE id = $1::uuid FOR NO KEY UPDATE`, nodeID, // a deploy that refers to the node can go on
	).Scan(&stored.bootID, &stored.sequence, &stored.retired); err != nil {
		return false, fmt.Errorf("load inventory version: %w", err)
	}
	next, ok := stored.advance(inv)
	if !ok {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE nodes SET inventory_boot_id = $2, inventory_sequence = $3, inventory_retired_boots = $4
		WHERE id = $1::uuid`, nodeID, next.bootID, next.sequence, append([]string{}, next.retired...)); err != nil {
		return false, fmt.Errorf("store inventory version: %w", err)
	}

	n := len(inv.Replicas)
	ids, states, containers := make([]string, 0, n), make([]string, 0, n), make([]string, 0, n)
	generations, restarts := make([]int64, 0, n), make([]int32, 0, n)
	for _, item := range inv.Replicas {
		ids = append(ids, item.ReplicaID)
		states = append(states, item.State)
		containers = append(containers, item.ContainerID)
		generations = append(generations, item.Generation)
		restarts = append(restarts, item.RestartCount)
	}
	if err := lockReportedWorkloads(ctx, tx, ids); err != nil {
		return false, err
	}
	// Status only moves towards "running", for a settled replica whose container was created
	// for the current generation. Everything else stays with ReportObserved:
	//   - a stopped container must keep status "running", or the self-heal query of
	//     ListDesiredWorkloadsForNode would stop sending it;
	//   - after a failed deploy the previous container may still run; that is not a success;
	//   - restart_count > 0 means the "failed" verdict came from a crash loop.
	rows, err := tx.Query(ctx, `
		WITH inventory AS (
			SELECT * FROM unnest($2::text[], $3::text[], $4::text[], $5::bigint[], $6::int[])
				AS t(replica_id, state, container_id, generation, restart_count)
		), adopted AS (
			SELECT wr.id, inventory.container_id,
			       inventory.state = 'running'
			         AND wr.desired_action = 'none'
			         AND inventory.generation = wr.desired_generation
			         AND (wr.status IN ('pending', 'deploying')
			              OR (wr.status = 'failed' AND inventory.restart_count = 0)) AS recovered
			FROM workload_replicas wr
			JOIN workloads w ON w.id = wr.workload_id
			JOIN inventory ON inventory.replica_id = wr.id::text
			WHERE wr.assigned_node_id = $1::uuid
			  AND w.status <> 'deleting'
			  AND (wr.desired_action = 'none'
			       OR (wr.desired_action = 'run' AND inventory.generation = wr.desired_generation))
		)
		UPDATE workload_replicas wr SET
			container_id = adopted.container_id,
			status = CASE WHEN recovered THEN 'running' ELSE wr.status END,
			ready = CASE WHEN recovered THEN TRUE ELSE wr.ready END,
			last_error = CASE WHEN recovered THEN '' ELSE wr.last_error END,
			updated_at = NOW()
		FROM adopted
		WHERE wr.id = adopted.id AND (recovered OR wr.container_id <> adopted.container_id)
		RETURNING wr.workload_id::text`,
		nodeID, ids, states, containers, generations, restarts)
	if err != nil {
		return false, fmt.Errorf("adopt inventory: %w", err)
	}
	changed := make([]string, 0)
	for rows.Next() {
		var workloadID string
		if err := rows.Scan(&workloadID); err != nil {
			rows.Close()
			return false, err
		}
		changed = append(changed, workloadID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("adopt inventory: %w", err)
	}
	slices.Sort(changed)
	for _, workloadID := range slices.Compact(changed) {
		if err := syncParentFromPrimary(ctx, tx, workloadID); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}
