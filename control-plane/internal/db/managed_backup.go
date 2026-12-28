package db

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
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

	newStatus, remote := "backing_up", backupS3Configured()
	file := fmt.Sprintf("%s-%s-%s.dump", engine, time.Now().UTC().Format("20060102T150405Z"), newVolumeOpID())
	if remote {
		// Without valid settings the upload can only fail, so say it now.
		if _, err := presignS3("PUT", backupObjectKey(databaseID, file), time.Now(), transferTime); err != nil {
			return managedOperationError("S3 is not set up correctly: %v", err)
		}
	}
	if kind == "restore" {
		newStatus = "restoring"
		// Copies that are only on another node cannot be read from this one.
		err := tx.QueryRow(ctx, `
			SELECT id::text, file, remote FROM managed_database_operations
			WHERE database_id = $1::uuid AND kind = 'backup' AND status = 'done'
			  AND ($2 = '' OR id::text = $2) AND (remote OR node_id = $3::uuid)
			ORDER BY created_at DESC LIMIT 1`, databaseID, backupID, nodeID).Scan(&backupID, &file, &remote)
		if errors.Is(err, pgx.ErrNoRows) {
			return managedOperationError("there is no backup to restore")
		}
		if err != nil {
			return err
		}
	}
	var operationID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO managed_database_operations (organization_id, database_id, kind, backup_id, node_id, file, remote, scheduled)
		VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, '')::uuid, $5::uuid, $6, $7, $8) RETURNING id::text`,
		tenantID, databaseID, kind, backupID, nodeID, file, remote, scheduled).Scan(&operationID); err != nil {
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
		SELECT id::text, kind, status, file, remote, scheduled, COALESCE(sent_at < NOW() - INTERVAL '`+managedOperationStart+`', FALSE)
		FROM managed_database_operations
		WHERE database_id = $1::uuid AND status IN ('pending', 'running')`, databaseID).
		Scan(&op.ID, &op.Kind, &op.Status, &op.File, &op.Remote, &op.Scheduled, &overdue)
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
		if desired.TransferURL, err = presignS3(method, backupObjectKey(desired.ID, op.File), time.Now(), transferTime); err != nil {
			desired.TransferError = err.Error()
		}
	}
	_, err = tx.Exec(ctx, `UPDATE managed_database_operations SET sent_at = COALESCE(sent_at, NOW()) WHERE id = $1::uuid`, op.ID)
	return err
}

func backupS3Configured() bool {
	return strings.TrimSpace(firstEnv("NORIX_BACKUP_S3_BUCKET", "AWS_S3_BUCKET")) != ""
}

func backupS3Prefix() string {
	prefix := strings.Trim(strings.TrimSpace(firstEnv("NORIX_BACKUP_S3_PREFIX", "NORIX_BACKUP_PREFIX")), "/")
	if prefix == "" {
		prefix = "norix/managed"
	}
	return prefix
}

func backupObjectKey(databaseID, filename string) string {
	return backupS3Prefix() + "/" + databaseID + "/" + filename
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func s3Credentials() (accessKey, secretKey, region, endpoint, bucket string, pathStyle bool, err error) {
	bucket = firstEnv("NORIX_BACKUP_S3_BUCKET", "AWS_S3_BUCKET")
	if bucket == "" {
		err = fmt.Errorf("NORIX_BACKUP_S3_BUCKET not set")
		return
	}
	accessKey = firstEnv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "NORIX_AWS_ACCESS_KEY_ID", "AWS_ACCESS_KEY_ID")
	secretKey = firstEnv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "NORIX_AWS_SECRET_ACCESS_KEY", "AWS_SECRET_ACCESS_KEY")
	if accessKey == "" || secretKey == "" {
		err = fmt.Errorf("S3 access key/secret required (AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY or NORIX_* equivalents)")
		return
	}
	region = firstEnv("NORIX_BACKUP_S3_REGION", "AWS_REGION", "AWS_DEFAULT_REGION")
	if region == "" {
		region = "us-east-1"
	}
	endpoint = strings.TrimRight(firstEnv("NORIX_BACKUP_S3_ENDPOINT", "AWS_ENDPOINT_URL"), "/")
	pathStyle = endpoint != "" || strings.EqualFold(os.Getenv("NORIX_BACKUP_S3_PATH_STYLE"), "1")
	return
}

func s3ObjectURL(endpoint, bucket, key string, pathStyle bool) (string, string) {
	key = strings.TrimPrefix(key, "/")
	if endpoint == "" {
		host := bucket + ".s3.amazonaws.com"
		return "https://" + host + "/" + key, host
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
		return endpoint + "/" + bucket + "/" + key, host
	}
	host := u.Host
	if pathStyle {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + bucket + "/" + key
	} else {
		host = bucket + "." + u.Host
		u.Host = host
		u.Path = "/" + key
	}
	return u.String(), host
}

// presignS3 returns a URL that allows one request on one object for a time (SigV4 in the query).
func presignS3(method, key string, now time.Time, valid time.Duration) (string, error) {
	return presignS3Query(method, key, nil, now, valid)
}

func presignS3Query(method, key string, extra url.Values, now time.Time, valid time.Duration) (string, error) {
	accessKey, secretKey, region, endpoint, bucket, pathStyle, err := s3Credentials()
	if err != nil {
		return "", err
	}
	rawURL, host := s3ObjectURL(endpoint, bucket, key, pathStyle)
	target, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	scope := stamp[:8] + "/" + region + "/s3/aws4_request"
	query := url.Values{
		"X-Amz-Algorithm":     {"AWS4-HMAC-SHA256"},
		"X-Amz-Credential":    {accessKey + "/" + scope},
		"X-Amz-Date":          {stamp},
		"X-Amz-Expires":       {strconv.Itoa(int(valid.Seconds()))},
		"X-Amz-SignedHeaders": {"host"},
	}
	if token := firstEnv("NORIX_BACKUP_S3_SESSION_TOKEN", "AWS_SESSION_TOKEN"); token != "" {
		query.Set("X-Amz-Security-Token", token)
	}
	for name, values := range extra {
		query[name] = values
	}
	// Encode sorts the keys, as the signature needs; it writes spaces as "+", which S3 does not accept.
	canonicalQuery := strings.ReplaceAll(query.Encode(), "+", "%20")
	request := strings.Join([]string{method, target.EscapedPath(), canonicalQuery, "host:" + host + "\n", "host", "UNSIGNED-PAYLOAD"}, "\n")
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, sha256Hex([]byte(request))}, "\n")
	signature := hex.EncodeToString(hmacSHA256(awsSigningKey(secretKey, stamp[:8], region, "s3"), []byte(toSign)))
	target.RawQuery = canonicalQuery + "&X-Amz-Signature=" + signature
	return target.String(), nil
}

func awsSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(data)
	return m.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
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
		       COALESCE(host_port, 0), COALESCE(container_id, ''), COALESCE(connection_uri, ''), COALESCE(last_error, ''), backup_keep, backup_next_at
		FROM managed_databases
		WHERE id = $1::uuid AND organization_id = $2::uuid`,
		databaseID, tenantID,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.EnvironmentID, &item.EnvironmentName, &item.Engine, &item.Name, &item.Status,
		&item.NodeID, &item.VolumePath, &item.BackupSchedule, &lastBackup,
		&item.HostPort, &item.ContainerID, &item.ConnectionURI, &item.LastError, &item.BackupKeep, &item.NextBackupAt,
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
