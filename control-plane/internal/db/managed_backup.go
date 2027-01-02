package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrManagedOperation says why a backup or a restore cannot start. Its text is for the user.
var ErrManagedOperation = errors.New("")

func managedOperationError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrManagedOperation}, args...)...)
}

// ManagedOperation is one backup or restore. The agent on the node of the database runs it (#511).
type ManagedOperation struct {
	ID, Kind, Status, BackupID, File, Error string
	Destination                             string // of a remote backup; empty: the one of the settings
	Remote, Scheduled                       bool
	SizeBytes                               int64
	CreatedAt                               time.Time
	FinishedAt                              *time.Time
}

// How long an agent can receive an operation without saying that it started.
const managedOperationStart = "2 minutes"

// Large files need time, and the agent gets a new URL with every plan.
const transferTime = 6 * time.Hour

// StartManagedOperation queues a backup, or a restore of backupID (empty: the newest one).
func StartManagedOperation(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID, kind, backupID string, actor AuditActor) (ManagedDatabase, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return ManagedDatabase{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return ManagedDatabase{}, err
	}
	if err := startManagedOperation(ctx, tx, tenantID, databaseID, kind, backupID, false, actor); err != nil {
		return ManagedDatabase{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ManagedDatabase{}, err
	}
	return GetManagedDatabase(ctx, pool, tenantID, databaseID)
}

// startManagedOperation writes nothing when it returns ErrManagedOperation.
func startManagedOperation(ctx context.Context, tx pgx.Tx, tenantID, databaseID, kind, backupID string, scheduled bool, actor AuditActor) error {
	var engine, status, nodeID string
	err := tx.QueryRow(ctx, `
		SELECT engine, status, COALESCE(node_id::text, '') FROM managed_databases
		WHERE id = $1::uuid AND organization_id = $2::uuid FOR UPDATE`, databaseID, tenantID).Scan(&engine, &status, &nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("managed database not found")
	}
	if err != nil {
		return err
	}
	if status == "backing_up" || status == "restoring" {
		return managedOperationError("another backup or restore of this database is running")
	}
	if status != "ready" || nodeID == "" {
		return managedOperationError("the database is not ready (status: %s)", status)
	}

	newStatus, remote, destination := "backing_up", false, ""
	file := fmt.Sprintf("%s-%s-%s.dump", engine, time.Now().UTC().Format("20060102T150405Z"), newVolumeOpID())
	if kind != "restore" {
		// Without valid settings the upload can only fail, so say it now.
		store, err := currentStore(ctx, tx)
		if err != nil {
			return managedOperationError("%s", storeProblem(err))
		}
		if store != nil {
			remote, destination = true, store.id
		}
	} else {
		newStatus = "restoring"
		// Copies that are only on another node cannot be read from this one.
		err := tx.QueryRow(ctx, `
			SELECT id::text, file, remote, COALESCE(destination_id::text, '') FROM managed_database_operations
			WHERE database_id = $1::uuid AND kind = 'backup' AND status = 'done'
			  AND ($2 = '' OR id::text = $2) AND (remote OR node_id = $3::uuid)
			ORDER BY created_at DESC LIMIT 1`, databaseID, backupID, nodeID).Scan(&backupID, &file, &remote, &destination)
		if errors.Is(err, pgx.ErrNoRows) {
			return managedOperationError("there is no backup to restore")
		}
		if err != nil {
			return err
		}
	}
	var operationID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO managed_database_operations (organization_id, database_id, kind, backup_id, node_id, file, remote, scheduled, destination_id)
		VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, '')::uuid, $5::uuid, $6, $7, $8, NULLIF($9, '')::uuid) RETURNING id::text`,
		tenantID, databaseID, kind, backupID, nodeID, file, remote, scheduled, destination).Scan(&operationID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE managed_databases SET status = $2, updated_at = NOW() WHERE id = $1::uuid`, databaseID, newStatus); err != nil {
		return err
	}
	return writeAudit(ctx, tx, tenantID, "database."+kind, "managed_database", databaseID, actor, map[string]string{
		"operation_id": operationID, "backup_id": backupID,
	})
}

// ListManagedOperations returns the last backups and restores of a database, newest first.
func ListManagedOperations(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string) ([]ManagedOperation, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, kind, status, COALESCE(backup_id::text, ''), file, error, remote, scheduled, size_bytes, created_at, finished_at
		FROM managed_database_operations WHERE database_id = $1::uuid ORDER BY created_at DESC LIMIT 300`, databaseID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ManagedOperation, error) {
		var op ManagedOperation
		err := row.Scan(&op.ID, &op.Kind, &op.Status, &op.BackupID, &op.File, &op.Error, &op.Remote, &op.Scheduled, &op.SizeBytes, &op.CreatedAt, &op.FinishedAt)
		return op, err
	})
}

// activeManagedOperation returns the operation in progress, and whether its agent has had time to start it.
func activeManagedOperation(ctx context.Context, tx pgx.Tx, databaseID string) (op ManagedOperation, overdue, found bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT id::text, kind, status, file, remote, scheduled, COALESCE(destination_id::text, ''), COALESCE(sent_at < NOW() - INTERVAL '`+managedOperationStart+`', FALSE)
		FROM managed_database_operations
		WHERE database_id = $1::uuid AND status IN ('pending', 'running')`, databaseID).
		Scan(&op.ID, &op.Kind, &op.Status, &op.File, &op.Remote, &op.Scheduled, &op.Destination, &overdue)
	if errors.Is(err, pgx.ErrNoRows) {
		return op, false, false, nil
	}
	return op, overdue, err == nil, err
}

// applyManagedOperation stores what the agent says about the operation in progress. It returns the
// status of the database while the operation continues, or "" when there is nothing in progress.
func applyManagedOperation(ctx context.Context, tx pgx.Tx, databaseID string, observed ObservedManagedDatabase) (string, error) {
	op, overdue, found, err := activeManagedOperation(ctx, tx, databaseID)
	if err != nil || !found {
		return "", err
	}
	status, message := "", observed.OperationError
	if observed.OperationID == op.ID {
		status = observed.OperationStatus
	} else if op.Status == "pending" && overdue {
		status, message = "failed", "the agent of this server did not start the operation; update the agent and try again"
	}
	switch status {
	case "done", "failed":
		if status == "failed" && message == "" {
			message = "the agent gave no reason"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE managed_database_operations
			SET status = $2, error = $3, size_bytes = $4, finished_at = NOW() WHERE id = $1::uuid`,
			op.ID, status, truncate(message, 1000), observed.OperationSize); err != nil {
			return "", err
		}
		if op.Kind == "backup" && status == "done" {
			if _, err := tx.Exec(ctx, `UPDATE managed_databases SET last_backup_at = NOW() WHERE id = $1::uuid`, databaseID); err != nil {
				return "", err
			}
		}
		if op.Scheduled && status == "done" {
			return "", pruneScheduledBackups(ctx, tx, databaseID)
		}
		if op.Scheduled {
			return "", reportFailedBackup(ctx, tx, databaseID, op.ID, message)
		}
		return "", nil
	case "running":
		if _, err := tx.Exec(ctx, `UPDATE managed_database_operations SET status = 'running' WHERE id = $1::uuid`, op.ID); err != nil {
			return "", err
		}
	}
	if op.Kind == "restore" {
		return "restoring", nil
	}
	return "backing_up", nil
}

// attachManagedOperation adds the operation in progress to the plan of the agent.
func attachManagedOperation(ctx context.Context, tx pgx.Tx, desired *DesiredManagedDatabase) error {
	op, _, found, err := activeManagedOperation(ctx, tx, desired.ID)
	if err != nil || !found {
		return err
	}
	desired.Operation, desired.OperationID, desired.BackupFile = op.Kind, op.ID, op.File
	if op.Remote {
		method := "PUT"
		if op.Kind == "restore" {
			method = "GET"
		}
		// The agent gets a URL for this one file, never the credentials of the bucket.
		store, err := storeOf(ctx, tx, op.Destination)
		if err == nil {
			desired.TransferURL, err = store.transfer(method, store.databaseKey(desired.ID, op.File))
		}
		if err != nil {
			desired.TransferError = err.Error()
		}
	}
	_, err = tx.Exec(ctx, `UPDATE managed_database_operations SET sent_at = COALESCE(sent_at, NOW()) WHERE id = $1::uuid`, op.ID)
	return err
}

// GetManagedDatabase loads one managed database by id.
func GetManagedDatabase(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string) (ManagedDatabase, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return ManagedDatabase{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return ManagedDatabase{}, err
	}
	var item ManagedDatabase
	var lastBackup *time.Time
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, project_id::text, environment_id::text, (SELECT e.name FROM environments e WHERE e.id = environment_id) AS environment_name, engine, name, status,
		       COALESCE(node_id::text, ''), volume_path, backup_schedule, last_backup_at,
		       COALESCE(host_port, 0), COALESCE(container_id, ''), COALESCE(connection_uri, ''), COALESCE(last_error, ''), backup_keep, backup_next_at, memory_limit_mb
		FROM managed_databases
		WHERE id = $1::uuid AND organization_id = $2::uuid`,
		databaseID, tenantID,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.EnvironmentID, &item.EnvironmentName, &item.Engine, &item.Name, &item.Status,
		&item.NodeID, &item.VolumePath, &item.BackupSchedule, &lastBackup,
		&item.HostPort, &item.ContainerID, &item.ConnectionURI, &item.LastError, &item.BackupKeep, &item.NextBackupAt, &item.MemoryLimitMB,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return ManagedDatabase{}, fmt.Errorf("managed database not found")
		}
		return ManagedDatabase{}, fmt.Errorf("get managed database: %w", err)
	}
	item.LastBackupAt = lastBackup
	return item, tx.Commit(ctx)
}
