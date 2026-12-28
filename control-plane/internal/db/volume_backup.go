package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrVolumeOperation says why a backup or a restore of a volume cannot start. Its text is for the user.
var ErrVolumeOperation = errors.New("")

func volumeOperationError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrVolumeOperation}, args...)...)
}

// VolumeOperation is one backup or restore of a volume. The agent of the node runs it (#484).
type VolumeOperation struct {
	ID, WorkloadID, Volume, Kind, Status, BackupID, NodeName, File, Error, SHA256 string
	Remote, Scheduled, NewVolume                                                  bool
	SizeBytes                                                                     int64
	CreatedAt                                                                     time.Time
	FinishedAt                                                                    *time.Time
	// DownloadURL is only in the plan of the agent.
	DownloadURL string
}

type VolumeBackupPlan struct {
	Volume, Schedule string
	Keep             int32
	NextAt           *time.Time
}

// What the page of an app shows: the operation in progress, and the last backups. The ones from before
// migration 62 are in the column.
func volumePendingSQL(table string) string {
	return `COALESCE(COALESCE((
		SELECT jsonb_build_object('id', o.id, 'op', o.kind, 'name', o.volume) FROM volume_operations o
		WHERE o.workload_id = ` + table + `.id AND o.kind = 'backup' AND o.status IN ('pending', 'running')
	), ` + table + `.volume_pending_op)::text, '')`
}

func volumeBackupsSQL(table string) string {
	return `(COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id', o.id, 'name', o.volume, 'status', o.status, 'error', o.error,
		                                    'created_at', to_char(o.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')) ORDER BY o.created_at DESC)
		FROM (SELECT * FROM volume_operations WHERE workload_id = ` + table + `.id AND kind = 'backup' AND status IN ('done', 'failed')
		      ORDER BY created_at DESC LIMIT 20) o
	), '[]'::jsonb) || COALESCE(` + table + `.volume_backups, '[]'::jsonb))::text`
}

func hasVolume(mounts []VolumeMount, name string) bool {
	for _, mount := range mounts {
		if mount.Name == name {
			return true
		}
	}
	return false
}

func volumeOperationActive(ctx context.Context, tx pgx.Tx, workloadID string) (active bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM volume_operations WHERE workload_id = $1::uuid AND status IN ('pending', 'running'))`, workloadID).Scan(&active)
	return active, err
}

func volumeObjectKey(workloadID, file string) string {
	return backupS3Prefix() + "/volumes/" + workloadID + "/" + file
}

type volumeApp struct {
	mounts []VolumeMount
	nodeID string
}

// lockVolumeApp locks an app that can start an operation, with its volumes and the node of its data.
func lockVolumeApp(ctx context.Context, tx pgx.Tx, workloadID string) (volumeApp, error) {
	var app volumeApp
	if err := lockLiveWorkload(ctx, tx, workloadID); err != nil {
		return app, err
	}
	var mounts, pending, nodeName, nodeStatus string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(w.volume_mounts::text, '[]'), COALESCE(w.volume_pending_op::text, ''),
		       COALESCE(n.id::text, ''), COALESCE(n.name, ''), COALESCE(n.status, '')
		FROM workloads w LEFT JOIN nodes n ON n.id = w.assigned_node_id WHERE w.id = $1::uuid`, workloadID).
		Scan(&mounts, &pending, &app.nodeID, &nodeName, &nodeStatus); err != nil {
		return app, err
	}
	var err error
	if app.mounts, err = DecodeVolumeMounts(mounts); err != nil {
		return app, err
	}
	active, err := volumeOperationActive(ctx, tx, workloadID)
	if err != nil {
		return app, err
	}
	_, deleting := DecodeVolumePendingOp(pending)
	switch {
	case active || deleting:
		return app, volumeOperationError("another operation with the volumes of this app is running")
	case app.nodeID == "":
		return app, volumeOperationError("the app has no server yet: deploy it once")
	case nodeStatus == "offline":
		return app, volumeOperationError("the server %s is offline", nodeName)
	}
	return app, nil
}

// StartVolumeBackup queues a backup of a volume. It goes to S3 when it is set up, and to the node otherwise.
func StartVolumeBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, volume string, actor AuditActor) (id string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		id, err = startVolumeBackup(ctx, tx, tenantID, workloadID, volume, false, actor)
		return err
	})
	return id, err
}

// startVolumeBackup writes nothing when it returns ErrVolumeOperation.
func startVolumeBackup(ctx context.Context, tx pgx.Tx, tenantID, workloadID, volume string, scheduled bool, actor AuditActor) (string, error) {
	app, err := lockVolumeApp(ctx, tx, workloadID)
	if err != nil {
		return "", err
	}
	if !hasVolume(app.mounts, volume) {
		return "", volumeOperationError("the app has no volume %q", volume)
	}
	remote := backupS3Configured()
	if remote {
		// Without valid settings the upload can only fail, so say it now.
		if _, err := presignPart("check", "check", 1); err != nil {
			return "", volumeOperationError("S3 is not set up correctly: %v", err)
		}
	}
	file := fmt.Sprintf("%s-%s.tar.gz", time.Now().UTC().Format("20060102T150405Z"), newVolumeOpID())
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO volume_operations (organization_id, workload_id, volume, kind, node_id, file, remote, scheduled)
		VALUES ($1::uuid, $2::uuid, $3, 'backup', $4::uuid, $5, $6, $7) RETURNING id::text`,
		tenantID, workloadID, volume, app.nodeID, file, remote, scheduled).Scan(&id); err != nil {
		return "", err
	}
	return id, writeAudit(ctx, tx, tenantID, "workload.volume_backup", "workload", workloadID, actor, map[string]string{"volume": volume, "op_id": id})
}

// RestoreVolume puts a backup in a volume of a stopped app, or in a volume that does not exist yet. The
// backup can be of another app of the organization: that is how a new app gets the data of a lost server.
func RestoreVolume(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, volume, backupID string, newVolume bool, actor AuditActor) (id string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		app, err := lockVolumeApp(ctx, tx, workloadID)
		if err != nil {
			return err
		}
		switch {
		case newVolume && !volumeNameRe.MatchString(volume):
			return volumeOperationError("the name %q is not valid: use letters, numbers, dots and dashes, up to 63", volume)
		case newVolume && hasVolume(app.mounts, volume):
			return volumeOperationError("the app already uses a volume %q: choose another name", volume)
		case !newVolume && !hasVolume(app.mounts, volume):
			return volumeOperationError("the app has no volume %q", volume)
		}
		if !newVolume {
			var stopped bool
			if err := tx.QueryRow(ctx, `
				SELECT w.status = 'stopped' AND NOT EXISTS (
					SELECT 1 FROM workload_replicas r WHERE r.workload_id = w.id AND (r.desired_action <> 'none' OR r.status <> 'stopped'))
				FROM workloads w WHERE w.id = $1::uuid`, workloadID).Scan(&stopped); err != nil {
				return err
			}
			if !stopped {
				return volumeOperationError("stop the app first, and wait until it has stopped: the restore replaces its data")
			}
		}
		// The lock waits for a backup that is being deleted.
		var file, sha256 string
		var remote bool
		err = tx.QueryRow(ctx, `
			SELECT file, sha256, remote FROM volume_operations
			WHERE id::text = $1 AND kind = 'backup' AND status = 'done' AND (remote OR node_id = $2::uuid) FOR SHARE`, backupID, app.nodeID).
			Scan(&file, &sha256, &remote)
		if errors.Is(err, pgx.ErrNoRows) {
			return volumeOperationError("this backup does not exist, or it is only on another server")
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO volume_operations (organization_id, workload_id, volume, kind, backup_id, node_id, file, remote, sha256, new_volume)
			VALUES ($1::uuid, $2::uuid, $3, 'restore', $4::uuid, $5::uuid, $6, $7, $8, $9) RETURNING id::text`,
			tenantID, workloadID, volume, backupID, app.nodeID, file, remote, sha256, newVolume).Scan(&id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "workload.volume_restore", "workload", workloadID, actor, map[string]string{
			"volume": volume, "op_id": id, "backup_id": backupID,
		})
	})
	return id, err
}

// ListVolumeOperations returns the last backups and restores of an app, newest first, and its plans.
func ListVolumeOperations(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (operations []VolumeOperation, plans []VolumeBackupPlan, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT o.id::text, o.volume, o.kind, o.status, COALESCE(o.backup_id::text, ''), COALESCE(n.name, ''), o.error, o.sha256,
			       o.remote, o.scheduled, o.new_volume, o.size_bytes, o.created_at, o.finished_at
			FROM volume_operations o LEFT JOIN nodes n ON n.id = o.node_id
			WHERE o.workload_id = $1::uuid ORDER BY o.created_at DESC, o.id LIMIT 300`, workloadID)
		if err != nil {
			return err
		}
		if operations, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (op VolumeOperation, err error) {
			op.WorkloadID = workloadID
			err = row.Scan(&op.ID, &op.Volume, &op.Kind, &op.Status, &op.BackupID, &op.NodeName, &op.Error, &op.SHA256,
				&op.Remote, &op.Scheduled, &op.NewVolume, &op.SizeBytes, &op.CreatedAt, &op.FinishedAt)
			return op, err
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT volume, schedule, keep, next_at FROM volume_backup_plans WHERE workload_id = $1::uuid ORDER BY volume`, workloadID)
		if err != nil {
			return err
		}
		plans, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (plan VolumeBackupPlan, err error) {
			return plan, row.Scan(&plan.Volume, &plan.Schedule, &plan.Keep, &plan.NextAt)
		})
		return err
	})
	return operations, plans, err
}

// SetVolumeBackupPlan changes the automatic backups of a volume. An empty schedule stops them and deletes
// nothing; keep = 0 does not change how many stay.
func SetVolumeBackupPlan(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, volume, schedule string, keep int32, actor AuditActor) (plan VolumeBackupPlan, err error) {
	schedule, next, err := backupPlan(schedule)
	if err != nil {
		return plan, volumeOperationError("%v", err)
	}
	if keep < 0 || keep > 100 {
		return plan, volumeOperationError("keep from 1 to 100 automatic backups")
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := lockLiveWorkload(ctx, tx, workloadID); err != nil {
			return err
		}
		var mounts string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(volume_mounts::text, '[]') FROM workloads WHERE id = $1::uuid`, workloadID).Scan(&mounts); err != nil {
			return err
		}
		if decoded, err := DecodeVolumeMounts(mounts); err != nil {
			return err
		} else if !hasVolume(decoded, volume) {
			return volumeOperationError("the app has no volume %q", volume)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO volume_backup_plans AS p (workload_id, volume, organization_id, schedule, keep, next_at)
			VALUES ($1::uuid, $2, $3::uuid, $4, COALESCE(NULLIF($5::int, 0), 7), $6)
			ON CONFLICT (workload_id, volume) DO UPDATE SET schedule = $4, next_at = $6, keep = COALESCE(NULLIF($5::int, 0), p.keep)
			RETURNING volume, schedule, keep, next_at`, workloadID, volume, tenantID, schedule, keep, next).
			Scan(&plan.Volume, &plan.Schedule, &plan.Keep, &plan.NextAt); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "workload.volume_backup_plan", "workload", workloadID, actor, map[string]string{
			"volume": volume, "schedule": schedule, "keep": fmt.Sprint(plan.Keep),
		})
	})
	return plan, err
}

// DeleteVolumeBackup marks a backup. Its file goes with the next plan of the agent, or with RunVolumeBackups from S3.
func DeleteVolumeBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, backupID string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE volume_operations b SET status = 'deleting'
			WHERE b.id::text = $2 AND b.workload_id = $1::uuid AND b.kind = 'backup' AND b.status = 'done'
			  AND NOT EXISTS (SELECT 1 FROM volume_operations r WHERE r.backup_id = b.id AND r.status IN ('pending', 'running'))`, workloadID, backupID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return volumeOperationError("this backup does not exist, or something is using it")
		}
		return writeAudit(ctx, tx, tenantID, "workload.volume_backup_deleted", "workload", workloadID, actor, map[string]string{"backup_id": backupID})
	})
}

// ListDesiredVolumeOperations returns what the node has to do: the operation in progress of each app, and
// the old backups to delete from its disk.
func ListDesiredVolumeOperations(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (out []VolumeOperation, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, workload_id::text, volume, CASE status WHEN 'deleting' THEN 'delete' ELSE kind END, file, remote, sha256, new_volume,
			       COALESCE((SELECT b.workload_id::text FROM volume_operations b WHERE b.id = o.backup_id), workload_id::text)
			FROM volume_operations o
			WHERE node_id = $1::uuid AND (status IN ('pending', 'running') OR status = 'deleting' AND NOT remote)
			ORDER BY created_at LIMIT 100`, nodeID)
		if err != nil {
			return err
		}
		var owner string
		if out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (op VolumeOperation, err error) {
			if err = row.Scan(&op.ID, &op.WorkloadID, &op.Volume, &op.Kind, &op.File, &op.Remote, &op.SHA256, &op.NewVolume, &owner); err != nil {
				return op, err
			}
			if op.Kind == "restore" && op.Remote {
				// The agent gets a URL for this one file, never the credentials of the bucket.
				if op.DownloadURL, err = presignS3("GET", volumeObjectKey(owner, op.File), time.Now(), transferTime); err != nil {
					op.DownloadURL, err = "", nil // the agent says that it could not download it
				}
			}
			return op, err
		}); err != nil || len(out) == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE volume_operations SET sent_at = NOW() WHERE node_id = $1::uuid AND status = 'pending' AND sent_at IS NULL`, nodeID)
		return err
	})
	return out, err
}

// activeVolumeUpload finds a backup to S3 that this node is making.
func activeVolumeUpload(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, operationID string) (key, uploadID string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var workloadID, file string
		err := tx.QueryRow(ctx, `
			SELECT workload_id::text, file, upload_id FROM volume_operations
			WHERE id::text = $1 AND node_id = $2::uuid AND kind = 'backup' AND remote AND status IN ('pending', 'running')`, operationID, nodeID).
			Scan(&workloadID, &file, &uploadID)
		key = volumeObjectKey(workloadID, file)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", volumeOperationError("this node is not making this backup")
	}
	return key, uploadID, err
}

// VolumeUploadPart returns the URL for one part of a backup. The first part starts the upload, again if the
// agent stopped in the middle.
func VolumeUploadPart(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, operationID string, part int32) (string, error) {
	if part < 1 || part > maxUploadParts {
		return "", volumeOperationError("the volume is too large: a backup in S3 has up to %d parts", maxUploadParts)
	}
	key, uploadID, err := activeVolumeUpload(ctx, pool, tenantID, nodeID, operationID)
	if err != nil {
		return "", err
	}
	if part == 1 {
		if uploadID != "" {
			_ = abortUpload(ctx, key, uploadID)
		}
		if uploadID, err = startUpload(ctx, key); err != nil {
			return "", volumeOperationError("%v", err)
		}
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE volume_operations SET upload_id = $2 WHERE id::text = $1`, operationID, uploadID)
			return err
		}); err != nil {
			return "", err
		}
	}
	if uploadID == "" {
		return "", volumeOperationError("the upload has not started")
	}
	return presignPart(key, uploadID, part)
}

// ObservedVolumeOperation is what the agent says about one operation.
type ObservedVolumeOperation struct {
	ID, Status, Error, SHA256 string
	SizeBytes                 int64
	ETags                     []string
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ApplyVolumeOperation stores the report of the agent. It changes nothing when the operation is not of this
// node or has already ended, so that the agent can repeat it.
func ApplyVolumeOperation(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, observed ObservedVolumeOperation) error {
	var kind string
	var remote, deleting bool
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT kind, remote, status = 'deleting' FROM volume_operations
			WHERE id::text = $1 AND node_id = $2::uuid AND status IN ('pending', 'running', 'deleting')`, observed.ID, nodeID).
			Scan(&kind, &remote, &deleting)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if deleting {
		if observed.Status != "done" {
			return nil // the next plan asks again
		}
		return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM volume_operations WHERE id::text = $1 AND status = 'deleting' AND NOT remote`, observed.ID)
			return err
		})
	}
	if kind == "backup" && observed.Status == "done" && !sha256Re.MatchString(observed.SHA256) {
		observed.Status, observed.Error = "failed", "the agent did not send the checksum"
	}
	if kind == "backup" && remote && (observed.Status == "done" || observed.Status == "failed") {
		key, uploadID, err := activeVolumeUpload(ctx, pool, tenantID, nodeID, observed.ID)
		if errors.Is(err, ErrVolumeOperation) {
			return nil
		}
		if err != nil {
			return err
		}
		if observed.Status == "done" {
			if err := finishUpload(ctx, key, uploadID, observed.ETags); err != nil {
				observed.Status, observed.Error = "failed", err.Error()
			}
		}
		if observed.Status == "failed" && uploadID != "" {
			_ = abortUpload(ctx, key, uploadID) // S3 keeps the parts, and their cost, until this
		}
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return finishVolumeOperation(ctx, tx, tenantID, observed)
	})
}

func finishVolumeOperation(ctx context.Context, tx pgx.Tx, tenantID string, observed ObservedVolumeOperation) error {
	if observed.Status != "done" && observed.Status != "failed" {
		_, err := tx.Exec(ctx, `UPDATE volume_operations SET status = 'running' WHERE id::text = $1 AND status = 'pending'`, observed.ID)
		return err
	}
	if observed.Status == "failed" && observed.Error == "" {
		observed.Error = "the agent gave no reason"
	}
	var workloadID, volume, kind string
	var scheduled bool
	err := tx.QueryRow(ctx, `
		UPDATE volume_operations SET status = $2, error = $3, size_bytes = $4, finished_at = NOW(),
			sha256 = CASE WHEN kind = 'backup' AND $2 = 'done' THEN $5 ELSE sha256 END, upload_id = ''
		WHERE id::text = $1 AND status IN ('pending', 'running')
		RETURNING workload_id::text, volume, kind, scheduled`,
		observed.ID, observed.Status, truncate(observed.Error, 1000), observed.SizeBytes, observed.SHA256).Scan(&workloadID, &volume, &kind, &scheduled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if kind != "backup" || !scheduled {
		return nil
	}
	if observed.Status == "failed" {
		return reportFailedVolumeBackup(ctx, tx, tenantID, workloadID, volume, observed.ID, observed.Error)
	}
	// Only backups that work count, so the last good one always stays. The ones made by hand are never here.
	if _, err := tx.Exec(ctx, `
		UPDATE volume_operations SET status = 'deleting' WHERE id IN (
			SELECT id FROM volume_operations b
			WHERE workload_id = $1::uuid AND volume = $2 AND kind = 'backup' AND scheduled AND status = 'done'
			  AND NOT EXISTS (SELECT 1 FROM volume_operations r WHERE r.backup_id = b.id AND r.status IN ('pending', 'running'))
			ORDER BY created_at DESC, id
			OFFSET COALESCE((SELECT keep FROM volume_backup_plans WHERE workload_id = $1::uuid AND volume = $2), 7))`, workloadID, volume); err != nil {
		return err
	}
	return pruneFailedVolumeBackups(ctx, tx, workloadID, volume)
}

func pruneFailedVolumeBackups(ctx context.Context, tx pgx.Tx, workloadID, volume string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM volume_operations WHERE id IN (
			SELECT id FROM volume_operations
			WHERE workload_id = $1::uuid AND volume = $2 AND scheduled AND status = 'failed'
			ORDER BY created_at DESC, id OFFSET $3)`, workloadID, volume, failedBackupsKept)
	return err
}

// reportFailedVolumeBackup leaves an alert and a notification, because nobody was looking.
func reportFailedVolumeBackup(ctx context.Context, tx pgx.Tx, tenantID, workloadID, volume, operationID, reason string) error {
	var projectID, projectName, name string
	if err := tx.QueryRow(ctx, `
		SELECT p.id::text, p.name, w.name FROM workloads w JOIN projects p ON p.id = w.project_id WHERE w.id = $1::uuid`, workloadID).
		Scan(&projectID, &projectName, &name); err != nil {
		return err
	}
	message := truncate(fmt.Sprintf("the automatic backup of the volume %s of %s failed: %s", volume, name, reason), 300)
	if err := EnqueueNotification(ctx, tx, tenantID, projectID, "backup.failed", "backup.failed:"+operationID, map[string]string{
		"event": "backup.failed", "project_id": projectID, "project_name": projectName,
		"workload_id": workloadID, "workload_name": name, "message": message,
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
		VALUES ($1::uuid, 'backup.failed', 'warning', $2, 'workload', $3)`, tenantID, message, workloadID); err != nil {
		return err
	}
	return pruneFailedVolumeBackups(ctx, tx, workloadID, volume)
}

// RunVolumeBackups is the turn of the control plane: it ends the operations that nobody will answer, starts
// the automatic backups whose time has come, and deletes the old files from S3.
func RunVolumeBackups(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := endLostVolumeOperations(ctx, tx, tenantID); err != nil {
			return err
		}
		return startVolumePlans(ctx, tx, tenantID)
	}); err != nil {
		return err
	}
	return deleteRemoteVolumeBackups(ctx, pool, tenantID)
}

func endLostVolumeOperations(ctx context.Context, tx pgx.Tx, tenantID string) error {
	// The file of a backup that was only on a deleted node is gone with it.
	if _, err := tx.Exec(ctx, `DELETE FROM volume_operations WHERE kind = 'backup' AND NOT remote AND node_id IS NULL AND status IN ('done', 'deleting')`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, node_id IS NULL FROM volume_operations
		WHERE status IN ('pending', 'running') AND (node_id IS NULL OR status = 'pending' AND sent_at < NOW() - INTERVAL '`+managedOperationStart+`')`)
	if err != nil {
		return err
	}
	type lost struct {
		id     string
		noNode bool
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item lost, err error) {
		return item, row.Scan(&item.id, &item.noNode)
	})
	if err != nil {
		return err
	}
	for _, item := range items {
		reason := "the agent of this server did not start the operation; update the agent and try again"
		if item.noNode {
			reason = "its server is no longer in Norix"
		}
		if err := finishVolumeOperation(ctx, tx, tenantID, ObservedVolumeOperation{ID: item.id, Status: "failed", Error: reason}); err != nil {
			return err
		}
	}
	return nil
}

// startVolumePlans gives one backup for each turn, also when two control planes run this: the row lock and
// next_at decide. A time that passed while the control plane was off counts once.
func startVolumePlans(ctx context.Context, tx pgx.Tx, tenantID string) error {
	type due struct {
		workloadID, volume, schedule string
		used                         bool
	}
	// With another operation in progress, the turn waits.
	rows, err := tx.Query(ctx, `
		SELECT p.workload_id::text, p.volume, p.schedule,
		       EXISTS (SELECT 1 FROM jsonb_array_elements(COALESCE(w.volume_mounts, '[]'::jsonb)) m WHERE m->>'name' = p.volume)
		FROM volume_backup_plans p JOIN workloads w ON w.id = p.workload_id
		WHERE p.next_at <= NOW() AND w.status <> 'deleting' AND w.volume_pending_op IS NULL
		  AND NOT EXISTS (SELECT 1 FROM volume_operations o WHERE o.workload_id = p.workload_id AND o.status IN ('pending', 'running'))
		ORDER BY p.next_at FOR UPDATE OF p SKIP LOCKED`)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item due, err error) {
		return item, row.Scan(&item.workloadID, &item.volume, &item.schedule, &item.used)
	})
	if err != nil {
		return err
	}
	started := map[string]bool{}
	for _, item := range items {
		if !item.used {
			if _, err := tx.Exec(ctx, `DELETE FROM volume_backup_plans WHERE workload_id = $1::uuid AND volume = $2`, item.workloadID, item.volume); err != nil {
				return err
			}
			continue
		}
		if started[item.workloadID] {
			continue // another volume of the same app: in the next turn
		}
		_, startErr := startVolumeBackup(ctx, tx, tenantID, item.workloadID, item.volume, true, AuditActor{})
		if startErr != nil && !errors.Is(startErr, ErrVolumeOperation) {
			return startErr
		}
		_, next, err := backupPlan(item.schedule)
		if err != nil && !errors.Is(err, ErrManagedOperation) {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE volume_backup_plans SET next_at = $3 WHERE workload_id = $1::uuid AND volume = $2`, item.workloadID, item.volume, next); err != nil {
			return err
		}
		if startErr == nil {
			started[item.workloadID] = true
			continue
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO volume_operations (organization_id, workload_id, volume, kind, status, scheduled, error, finished_at)
			VALUES ($1::uuid, $2::uuid, $3, 'backup', 'failed', TRUE, $4, NOW()) RETURNING id::text`,
			tenantID, item.workloadID, item.volume, truncate(startErr.Error(), 1000)).Scan(&id); err != nil {
			return err
		}
		if err := reportFailedVolumeBackup(ctx, tx, tenantID, item.workloadID, item.volume, id, startErr.Error()); err != nil {
			return err
		}
	}
	return nil
}

func deleteRemoteVolumeBackups(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	type object struct{ id, workloadID, file string }
	var objects []object
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, workload_id::text, file FROM volume_operations WHERE status = 'deleting' AND remote ORDER BY random() LIMIT 20`)
		if err != nil {
			return err
		}
		objects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (item object, err error) {
			return item, row.Scan(&item.id, &item.workloadID, &item.file)
		})
		return err
	}); err != nil {
		return err
	}
	for _, item := range objects {
		failure := deleteS3(ctx, volumeObjectKey(item.workloadID, item.file))
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			if failure != nil {
				_, err := tx.Exec(ctx, `UPDATE volume_operations SET error = $2 WHERE id = $1::uuid`, item.id, truncate(failure.Error(), 1000))
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM volume_operations WHERE id = $1::uuid`, item.id)
			return err
		}); err != nil {
			return err
		}
		if failure != nil {
			return failure // The next one would fail for the same reason, after the same wait.
		}
	}
	return nil
}
