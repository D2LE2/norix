package db

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CreateDatabaseForApp makes the database of a service of the catalog, with daily backups, and puts both on
// the same node: the app reaches it through the private network of its environment (#329). It returns the
// address with its password. With an error it can also return an id: that database is left without its app.
func CreateDatabaseForApp(ctx context.Context, pool *pgxpool.Pool, tenantID string, workload *Workload, engine string, actor AuditActor) (id, address string, err error) {
	node, err := PickScheduledNode(ctx, pool, tenantID, ScheduleRequestFromWorkload(*workload))
	if err != nil {
		return "", "", err
	}
	name := workload.Name + "-db"
	database, err := CreateManagedDatabase(ctx, pool, tenantID, workload.ProjectID, workload.EnvironmentID, engine, name, "0 3 * * *", 0)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return "", "", managedOperationError("there is already a database called %s: choose another name for the service", name)
		}
		return "", "", err
	}
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// No agent looked at it yet, or the one that did took it: then the app goes there.
		return tx.QueryRow(ctx, `UPDATE managed_databases SET node_id = COALESCE(node_id, $2::uuid) WHERE id = $1::uuid RETURNING node_id::text`, database.ID, node.ID).Scan(&node.ID)
	}); err != nil {
		return database.ID, "", err
	}
	workload.PreferredNodeID = &node.ID
	address, err = RevealManagedDatabaseURI(ctx, pool, tenantID, database.ID, actor)
	return database.ID, address, err
}
