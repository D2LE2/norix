package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrPreferredNodeNotFound is returned for a node that the organization does not have.
var ErrPreferredNodeNotFound = errors.New("the chosen node does not exist")

// savePreferredNode stores the node that the user chose, "" for automatic. Without a value it keeps the
// saved one, so a client that does not know the field changes nothing (#574).
func savePreferredNode(ctx context.Context, tx pgx.Tx, workload *Workload) error {
	if workload.PreferredNodeID == nil {
		var saved string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(preferred_node_id::text, '') FROM workloads WHERE id = $1::uuid`,
			workload.ID).Scan(&saved); err != nil {
			return fmt.Errorf("load the preferred node: %w", err)
		}
		workload.PreferredNodeID = &saved
		return nil
	}
	// The foreign key does not see tenants: this read does.
	if *workload.PreferredNodeID != "" {
		var found bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE id::text = $1)`, *workload.PreferredNodeID).Scan(&found); err != nil {
			return fmt.Errorf("find the preferred node: %w", err)
		}
		if !found {
			return ErrPreferredNodeNotFound
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE workloads SET preferred_node_id = NULLIF($2, '')::uuid WHERE id = $1::uuid`,
		workload.ID, *workload.PreferredNodeID); err != nil {
		return fmt.Errorf("save the preferred node: %w", err)
	}
	return nil
}

func preferredNode(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (string, error) {
	if workloadID == "" {
		return "", nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT COALESCE(preferred_node_id::text, '') FROM workloads WHERE id = $1::uuid`, workloadID).Scan(&id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("load the preferred node: %w", err)
	}
	return id, nil
}

// ReplicaPlace says where a replica is.
type ReplicaPlace struct {
	Index       int32
	NodeID      string
	NodeName    string
	NodeAddress string
	Status      string
	HostPort    int32
	Ready       bool
}

func addReplicaPlaces(ctx context.Context, tx pgx.Tx, projectID string, workloads []Workload) error {
	rows, err := tx.Query(ctx, `
		SELECT wr.workload_id::text, wr.replica_index, COALESCE(n.id::text, ''), COALESCE(n.name, ''), COALESCE(n.address, ''),
		       wr.status, COALESCE(wr.host_port, 0),
		       wr.ready AND wr.container_id <> '' AND wr.status IN ('running', 'deploying', 'failed') AND COALESCE(n.status = 'online', FALSE)
		FROM workload_replicas wr
		JOIN workloads w ON w.id = wr.workload_id
		LEFT JOIN nodes n ON n.id = wr.assigned_node_id
		WHERE w.project_id = $1::uuid
		ORDER BY wr.replica_index`, projectID)
	if err != nil {
		return fmt.Errorf("list replicas: %w", err)
	}
	defer rows.Close()
	places := map[string][]ReplicaPlace{}
	for rows.Next() {
		var id string
		var place ReplicaPlace
		if err := rows.Scan(&id, &place.Index, &place.NodeID, &place.NodeName, &place.NodeAddress,
			&place.Status, &place.HostPort, &place.Ready); err != nil {
			return fmt.Errorf("scan replica: %w", err)
		}
		places[id] = append(places[id], place)
	}
	for i := range workloads {
		workloads[i].Replicas = places[workloads[i].ID]
	}
	return rows.Err()
}
