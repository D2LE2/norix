package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Failed automatic backups that stay in the history.
const failedBackupsKept = 20

// backupPlan checks a schedule and returns it without extra spaces, with its next time.
func backupPlan(schedule string) (string, *time.Time, error) {
	schedule = strings.Join(strings.Fields(schedule), " ")
	if schedule == "" {
		return "", nil, nil
	}
	cron, err := parseCron(schedule)
	if err != nil {
		return "", nil, managedOperationError("%v", err)
	}
	next, ok := cron.next(time.Now().UTC())
	if !ok {
		return "", nil, managedOperationError("the schedule %q has no date", schedule)
	}
	return schedule, &next, nil
}

// SetManagedBackupPlan changes the automatic backups of a database. An empty schedule stops them and
// deletes nothing; keep = 0 does not change how many stay.
func SetManagedBackupPlan(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID, schedule string, keep int32, actor AuditActor) (ManagedDatabase, error) {
	schedule, next, err := backupPlan(schedule)
	if err != nil {
		return ManagedDatabase{}, err
	}
	if keep < 0 || keep > 100 {
		return ManagedDatabase{}, managedOperationError("keep from 1 to 100 automatic backups")
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE managed_databases SET backup_schedule = $2, backup_next_at = $3, updated_at = NOW(),
				backup_keep = CASE WHEN $4::int > 0 THEN $4::int ELSE backup_keep END
			WHERE id = $1::uuid AND status <> 'deleting'`, databaseID, schedule, next, keep)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("managed database not found")
		}
		return writeAudit(ctx, tx, tenantID, "database.backup_plan", "managed_database", databaseID, actor, map[string]string{
			"schedule": schedule, "keep": fmt.Sprint(keep),
		})
	})
	if err != nil {
		return ManagedDatabase{}, err
	}
	return GetManagedDatabase(ctx, pool, tenantID, databaseID)
}

// DeleteManagedBackup marks a backup. Its file goes from the node with the next plan of the agent, and
// from S3 with DeleteRemoteBackups.
func DeleteManagedBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID, backupID string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The lock waits for a restore that is starting with this backup.
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM managed_databases WHERE id = $1::uuid FOR UPDATE`, databaseID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("managed database not found")
		}
		if err != nil {
			return err
		}
		if status == "restoring" {
			return managedOperationError("wait until the restore of this database ends")
		}
		tag, err := tx.Exec(ctx, `
			UPDATE managed_database_operations SET status = 'deleting'
			WHERE id::text = $2 AND database_id = $1::uuid AND kind = 'backup' AND status = 'done'`, databaseID, backupID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return managedOperationError("this backup does not exist or is being deleted")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE managed_databases SET last_backup_at = (
				SELECT max(finished_at) FROM managed_database_operations
				WHERE database_id = $1::uuid AND kind = 'backup' AND status = 'done')
			WHERE id = $1::uuid`, databaseID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "database.backup_deleted", "managed_database", databaseID, actor, map[string]string{"backup_id": backupID})
	})
}

// pruneScheduledBackups keeps the newest automatic backups. Only backups that work count, so the last
// good one always stays, and the ones that a person made are never here.
func pruneScheduledBackups(ctx context.Context, tx pgx.Tx, databaseID string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE managed_database_operations SET status = 'deleting' WHERE id IN (
			SELECT id FROM managed_database_operations
			WHERE database_id = $1::uuid AND kind = 'backup' AND scheduled AND status = 'done'
			ORDER BY created_at DESC, id
			OFFSET (SELECT backup_keep FROM managed_databases WHERE id = $1::uuid))`, databaseID); err != nil {
		return err
	}
	return pruneFailedBackups(ctx, tx, databaseID)
}

func pruneFailedBackups(ctx context.Context, tx pgx.Tx, databaseID string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM managed_database_operations WHERE id IN (
			SELECT id FROM managed_database_operations
			WHERE database_id = $1::uuid AND scheduled AND status = 'failed'
			ORDER BY created_at DESC, id OFFSET $2)`, databaseID, failedBackupsKept)
	return err
}

// reportFailedBackup leaves an alert and a notification, because nobody was looking.
func reportFailedBackup(ctx context.Context, tx pgx.Tx, databaseID, operationID, reason string) error {
	var tenantID, projectID, projectName, name string
	if err := tx.QueryRow(ctx, `
		SELECT d.organization_id::text, d.project_id::text, p.name, d.name
		FROM managed_databases d JOIN projects p ON p.id = d.project_id WHERE d.id = $1::uuid`, databaseID).
		Scan(&tenantID, &projectID, &projectName, &name); err != nil {
		return err
	}
	message := truncate(fmt.Sprintf("the automatic backup of %s failed: %s", name, reason), 300)
	if err := EnqueueNotification(ctx, tx, tenantID, projectID, "backup.failed", "backup.failed:"+operationID, map[string]string{
		"event": "backup.failed", "project_id": projectID, "project_name": projectName,
		"database_id": databaseID, "database_name": name, "message": message,
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
		VALUES ($1::uuid, 'backup.failed', 'warning', $2, 'managed_database', $3)`, tenantID, message, databaseID); err != nil {
		return err
	}
	return pruneFailedBackups(ctx, tx, databaseID)
}

// StartScheduledBackups starts the automatic backups whose time has come. A time that passed while the
// control plane was off counts once. The row lock and backup_next_at give one backup for each turn,
// also when two control planes run this.
func StartScheduledBackups(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		type due struct{ id, schedule, nodeName, nodeStatus string }
		// With another operation in progress, or before the first start, the turn waits.
		rows, err := tx.Query(ctx, `
			SELECT d.id::text, d.backup_schedule, COALESCE(n.name, ''), COALESCE(n.status, '')
			FROM managed_databases d LEFT JOIN nodes n ON n.id = d.node_id
			WHERE d.organization_id = $1::uuid AND d.backup_next_at <= NOW() AND d.status IN ('ready', 'failed')
			ORDER BY d.backup_next_at FOR UPDATE OF d SKIP LOCKED`, tenantID)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var item due
			return item, row.Scan(&item.id, &item.schedule, &item.nodeName, &item.nodeStatus)
		})
		if err != nil {
			return err
		}
		for _, item := range items {
			_, next, err := backupPlan(item.schedule)
			if err != nil && !errors.Is(err, ErrManagedOperation) {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE managed_databases SET backup_next_at = $2 WHERE id = $1::uuid`, item.id, next); err != nil {
				return err
			}
			if item.nodeStatus == "offline" {
				err = managedOperationError("the server %s is offline", item.nodeName)
			} else {
				err = startManagedOperation(ctx, tx, tenantID, item.id, "backup", "", true, AuditActor{})
			}
			if err == nil {
				continue
			}
			if !errors.Is(err, ErrManagedOperation) {
				return err
			}
			var operationID string
			if err := tx.QueryRow(ctx, `
				INSERT INTO managed_database_operations (organization_id, database_id, kind, status, scheduled, file, error, finished_at)
				VALUES ($1::uuid, $2::uuid, 'backup', 'failed', TRUE, '', $3, NOW()) RETURNING id::text`,
				tenantID, item.id, truncate(err.Error(), 1000)).Scan(&operationID); err != nil {
				return err
			}
			if err := reportFailedBackup(ctx, tx, item.id, operationID, err.Error()); err != nil {
				return err
			}
		}
		return nil
	})
}

// attachDeletedBackups adds to the plan the files that this node has to delete.
func attachDeletedBackups(ctx context.Context, tx pgx.Tx, desired *DesiredManagedDatabase, nodeID string) error {
	rows, err := tx.Query(ctx, `
		SELECT file FROM managed_database_operations
		WHERE database_id = $1::uuid AND status = 'deleting' AND node_id = $2::uuid AND file <> ''
		ORDER BY created_at LIMIT 100`, desired.ID, nodeID)
	if err != nil {
		return err
	}
	desired.DeleteBackupFiles, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return err
}

// applyDeletedBackups stores the files that are no longer on the node.
func applyDeletedBackups(ctx context.Context, tx pgx.Tx, databaseID, nodeID string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE managed_database_operations SET node_id = NULL
		WHERE database_id = $1::uuid AND status = 'deleting' AND node_id = $2::uuid AND file = ANY($3)`, databaseID, nodeID, files); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM managed_database_operations
		WHERE database_id = $1::uuid AND status = 'deleting' AND node_id IS NULL AND NOT remote`, databaseID)
	return err
}

// DeleteRemoteBackups deletes from S3 the backups marked for it, and forgets the ones without any file.
func DeleteRemoteBackups(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	type object struct{ id, databaseID, file string }
	var objects []object
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM managed_database_operations WHERE status = 'deleting' AND node_id IS NULL AND NOT remote`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, database_id::text, file FROM managed_database_operations
			WHERE status = 'deleting' AND remote ORDER BY random() LIMIT 20`)
		if err != nil {
			return err
		}
		objects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (object, error) {
			var item object
			return item, row.Scan(&item.id, &item.databaseID, &item.file)
		})
		return err
	}); err != nil {
		return err
	}
	var failure error
	for _, item := range objects {
		reason := ""
		if err := deleteS3(ctx, backupObjectKey(item.databaseID, item.file)); err != nil {
			reason, failure = err.Error(), err
		}
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				UPDATE managed_database_operations SET remote = ($2 <> ''), error = $2 WHERE id = $1::uuid`, item.id, truncate(reason, 1000))
			return err
		}); err != nil {
			return err
		}
		if reason != "" {
			break // The next one would fail for the same reason, after the same wait.
		}
	}
	return failure
}

// deleteS3 is also right when the object does not exist.
func deleteS3(ctx context.Context, key string) error {
	target, err := presignS3(http.MethodDelete, key, time.Now(), 5*time.Minute)
	if err != nil {
		return fmt.Errorf("S3: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return errors.New("S3: the address is not valid")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		// The error of the client has the URL, which is a temporary key.
		return errors.New("S3 does not answer")
	}
	defer response.Body.Close()
	if response.StatusCode/100 == 2 || response.StatusCode == http.StatusNotFound {
		return nil
	}
	text, _ := io.ReadAll(io.LimitReader(response.Body, 300))
	return fmt.Errorf("S3 did not delete the file: %s %s", response.Status, strings.TrimSpace(string(text)))
}
