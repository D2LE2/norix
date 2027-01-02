package db

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const minDatabaseMemoryMB = 64

// databaseMemorySQL is the memory that the databases and their replicas reserve in the node n (#832).
const databaseMemorySQL = `(SELECT COALESCE(SUM(d.memory_limit_mb), 0)::bigint FROM managed_databases d
	WHERE d.status <> 'deleting' AND (d.node_id = n.id OR EXISTS (
		SELECT FROM managed_database_replicas r WHERE r.database_id = d.id AND r.node_id = n.id AND r.status NOT IN ('removing', 'old_primary'))))`

func checkDatabaseMemory(limitMB int64) error {
	if limitMB != 0 && limitMB < minDatabaseMemoryMB {
		return managedOperationError("the memory of a database is %d MB or more, or 0 for no limit", minDatabaseMemoryMB)
	}
	return nil
}

// SetManagedDatabaseMemory changes the most memory that a database can use, also of its replica. Its node does it
// without stopping it.
func SetManagedDatabaseMemory(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string, limitMB int64, actor AuditActor) error {
	if err := checkDatabaseMemory(limitMB); err != nil {
		return err
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, status, _, name, err := lockDatabase(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		if status == "deleting" {
			return managedOperationError("the database is being deleted")
		}
		if limitMB > 0 {
			rows, err := tx.Query(ctx, `
				SELECT n.name, n.memory_total_mb, n.app_usage FROM nodes n
				WHERE n.id IN (SELECT node_id FROM managed_databases WHERE id = $1::uuid
				               UNION SELECT node_id FROM managed_database_replicas WHERE database_id = $1::uuid AND status NOT IN ('removing', 'old_primary'))`, databaseID)
			if err != nil {
				return err
			}
			var node string
			var total int64
			var knows bool // the agents that measure the databases also limit them: both came in the same version
			if _, err := pgx.ForEachRow(rows, []any{&node, &total, &knows}, func() error {
				if !knows {
					return managedOperationError("%s needs a newer agent to limit the memory of a database: update it first", node)
				}
				if total > 0 && limitMB >= total {
					return managedOperationError("%s has %d MB in total: choose less", node, total)
				}
				return nil
			}); err != nil {
				return err
			}
			var used int64
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE((SELECT memory_bytes FROM usage_samples
				                 WHERE database_id = $1::uuid AND ts > NOW() - make_interval(secs => $2) ORDER BY ts DESC LIMIT 1), 0)`,
				databaseID, usageNow.Seconds()).Scan(&used); err != nil {
				return err
			}
			if limitMB<<20 < used/10*11 {
				return managedOperationError("%s uses %d MB now: choose more, or it would start again", name, used>>20)
			}
		}
		var before int64
		if err := tx.QueryRow(ctx, `
			UPDATE managed_databases d SET memory_limit_mb = $2, updated_at = NOW() FROM managed_databases old
			WHERE d.id = $1::uuid AND old.id = d.id RETURNING old.memory_limit_mb`, databaseID, limitMB).Scan(&before); err != nil {
			return err
		}
		if before == limitMB {
			return nil
		}
		return writeAudit(ctx, tx, tenantID, "database.memory_set", "managed_database", databaseID, actor, map[string]string{
			"name": name, "from_mb": strconv.FormatInt(before, 10), "to_mb": strconv.FormatInt(limitMB, 10),
		})
	})
}
