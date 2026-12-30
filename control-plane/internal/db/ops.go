package db

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Backup struct {
	ID             string
	OrganizationID string
	Filename       string
	SizeBytes      int64
	Status         string
	Message        string
	CreatedBy      string
	CreatedAt      time.Time
	Remote         bool // it is also in the destination
	destination    string
}

type AlertEvent struct {
	ID           int64
	Kind         string
	Severity     string
	Message      string
	ResourceType string
	ResourceID   string
	Delivered    bool
	CreatedAt    time.Time
}

// pgDumpArgs writes a plain SQL dump that drops objects before creating them.
func pgDumpArgs(dsn, path string) []string {
	return []string{"--no-owner", "--no-acl", "--clean", "--if-exists", "--dbname=" + dsn, "--file=" + path}
}

// publicSchemaResetSQL drops the live schema so a dump that only has CREATE
// statements can be applied again. pg_dump without --clean hits
// "relation already exists" (psql exit 3) on the second restore.
func publicSchemaResetSQL() string {
	return `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend'; DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public AUTHORIZATION CURRENT_USER;`
}

// The list of backups is not part of what a restore takes back: without this, the backups made after
// the dump, and the one in use, disappear from the panel while their files stay on the disk (#306).
const (
	keepBackupsSQL = `CREATE TEMP TABLE kept_backups AS SELECT * FROM public.backups`
	// With the columns that the table has in the dump: it can be of an older version.
	writeBackupsSQL = `INSERT INTO public.backups SELECT (jsonb_populate_record(NULL::public.backups, to_jsonb(k))).* FROM pg_temp.kept_backups k
		WHERE organization_id IN (SELECT id FROM public.organizations) ON CONFLICT (id) DO NOTHING`
)

// restoreArgs applies the dump in one transaction: when it fails, the live database does not change.
// The reports of the nodes in the dump are old, and that would mark them all offline (#591).
func restoreArgs(file string) []string {
	return []string{"-v", "ON_ERROR_STOP=1", "--single-transaction", "-c", keepBackupsSQL, "-c", publicSchemaResetSQL(), "-f", file, "-c", writeBackupsSQL,
		"-c", "UPDATE public.nodes SET last_seen_at = NOW() WHERE status = 'online'"}
}

// restorableDump copies a dump without the setting that pg_dump writes since version 17 and older
// servers reject (#607). It only looks at the settings at the top, never at the data.
func restorableDump(path string) (string, error) {
	source, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer source.Close()
	target, err := os.CreateTemp(filepath.Dir(path), "restore-*.sql") // only the owner can read it
	if err != nil {
		return "", err
	}
	reader := bufio.NewReader(source)
	for {
		line, readErr := reader.ReadString('\n')
		if strings.TrimSpace(line) != "SET transaction_timeout = 0;" {
			_, err = target.WriteString(line)
		}
		if err == nil && readErr != nil && readErr != io.EOF {
			err = readErr
		}
		if err != nil || readErr == io.EOF || !dumpSetting(line) {
			break
		}
	}
	if err == nil {
		_, err = io.Copy(target, reader)
	}
	if closeErr := target.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(target.Name())
		return "", err
	}
	return target.Name(), nil
}

func dumpSetting(line string) bool {
	line = strings.TrimSpace(line)
	for _, prefix := range []string{"--", "SET ", "SELECT pg_catalog.set_config(", `\restrict `} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return line == ""
}

func BackupDir() string {
	if value := strings.TrimSpace(os.Getenv("NORIX_BACKUP_DIR")); value != "" {
		return value
	}
	return filepath.Join(os.TempDir(), "norix-backups")
}

func pgTool(envKey, fallback string) (string, error) {
	if value := strings.TrimSpace(os.Getenv(envKey)); value != "" {
		return value, nil
	}
	if path, err := exec.LookPath(fallback); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("%s not found in PATH (install postgresql-client or set %s)", fallback, envKey)
}

func postgresDockerContainer() string {
	if value := strings.TrimSpace(os.Getenv("NORIX_PG_DOCKER")); value != "" {
		return value
	}
	// deploy/postgresql uses container_name norix-postgres; plain compose may use …-1.
	for _, name := range []string{"norix-postgres", "norix-postgres-1"} {
		cmd := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", name)
		out, err := cmd.CombinedOutput()
		if err == nil && strings.EqualFold(strings.TrimSpace(string(out)), "true") {
			return name
		}
	}
	return "norix-postgres"
}

func CreatePostgresBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, createdBy string) (_ Backup, err error) {
	finish := panelTasks.start(tenantID, "panel_backup")
	defer func() { finish(err) }()
	dir := BackupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Backup{}, err
	}
	// With microseconds: two backups of the same second must not share a file.
	stamp := time.Now().UTC().Format("20060102-150405.000000")
	filename := fmt.Sprintf("norix-%s-%s.sql", tenantID[:8], stamp)
	path := filepath.Join(dir, filename)

	dsn := os.Getenv("MIGRATION_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		return Backup{}, fmt.Errorf("DATABASE_URL required for backups")
	}

	status := "completed"
	message := ""
	var size int64

	if bin, err := pgTool("NORIX_PG_DUMP", "pg_dump"); err == nil {
		cmd := exec.CommandContext(ctx, bin, pgDumpArgs(dsn, path)...)
		output, runErr := cmd.CombinedOutput()
		message = strings.TrimSpace(string(output))
		if runErr != nil {
			status = "failed"
			message = fmt.Sprintf("pg_dump failed: %v (%s)", runErr, message)
		}
	} else {
		// Fallback: stream pg_dump from the Postgres docker container onto the host file.
		outFile, createErr := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if createErr != nil {
			return Backup{}, createErr
		}
		container := postgresDockerContainer()
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "pg_dump", "-U", "norix", "--no-owner", "--no-acl", "--clean", "--if-exists", "norix")
		cmd.Stdout = outFile
		var stderr strings.Builder
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		_ = outFile.Close()
		message = strings.TrimSpace(stderr.String())
		if runErr != nil {
			status = "failed"
			message = fmt.Sprintf("pg_dump via docker (%s) failed: %v (%s); also: %v", container, runErr, message, err)
		} else if message == "" {
			message = fmt.Sprintf("pg_dump via docker container %s", container)
		}
	}

	if status == "completed" {
		if info, statErr := os.Stat(path); statErr == nil {
			size = info.Size()
		}
	}
	remote, destination, checksum := false, "", ""
	if status == "completed" {
		if checksum, err = fileChecksum(path); err != nil {
			return Backup{}, err
		}
		var problem string
		if remote, destination, problem = keepOutside(ctx, pool, tenantID, path); problem != "" {
			message = problem
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Backup{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Backup{}, err
	}
	var backup Backup
	err = tx.QueryRow(ctx, `
		INSERT INTO backups (organization_id, filename, size_bytes, status, message, created_by, remote, destination_id, sha256)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, $9)
		RETURNING id::text, organization_id::text, filename, size_bytes, status, message, created_by, created_at, remote, COALESCE(destination_id::text, '')`,
		tenantID, filename, size, status, message, createdBy, remote, destination, checksum,
	).Scan(&backup.ID, &backup.OrganizationID, &backup.Filename, &backup.SizeBytes, &backup.Status, &backup.Message, &backup.CreatedBy, &backup.CreatedAt, &backup.Remote, &backup.destination)
	if err != nil {
		return Backup{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Backup{}, err
	}
	if status == "failed" {
		return backup, fmt.Errorf("%s", message)
	}
	return backup, nil
}

func fileChecksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func GetBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, backupID string) (Backup, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Backup{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Backup{}, err
	}
	var backup Backup
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, filename, size_bytes, status, message, created_by, created_at, remote, COALESCE(destination_id::text, '')
		FROM backups WHERE id = $1::uuid`, backupID).Scan(
		&backup.ID, &backup.OrganizationID, &backup.Filename, &backup.SizeBytes, &backup.Status, &backup.Message, &backup.CreatedBy, &backup.CreatedAt, &backup.Remote, &backup.destination,
	)
	if err != nil {
		return Backup{}, fmt.Errorf("backup not found")
	}
	return backup, tx.Commit(ctx)
}

func ListBackups(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]Backup, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, organization_id::text, filename, size_bytes, status, message, created_by, created_at, remote, COALESCE(destination_id::text, '')
		FROM backups ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Backup, 0)
	for rows.Next() {
		var item Backup
		if err := rows.Scan(&item.ID, &item.OrganizationID, &item.Filename, &item.SizeBytes, &item.Status, &item.Message, &item.CreatedBy, &item.CreatedAt, &item.Remote, &item.destination); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// RestoreDump puts a dump in the place of the database of the panel. The message is what psql printed.
func RestoreDump(ctx context.Context, path string) (message string, err error) {
	// Prefer the migration (superuser) DSN so DROP SCHEMA / restore can succeed.
	dsn := strings.TrimSpace(os.Getenv("MIGRATION_DATABASE_URL"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		return "", fmt.Errorf("MIGRATION_DATABASE_URL or DATABASE_URL required for restore")
	}
	path, err = restorableDump(path)
	if err != nil {
		return "", fmt.Errorf("prepare the backup: %w", err)
	}
	defer os.Remove(path)

	if bin, lookPathErr := pgTool("NORIX_PSQL", "psql"); lookPathErr == nil {
		output, runErr := exec.CommandContext(ctx, bin, append([]string{dsn}, restoreArgs(path)...)...).CombinedOutput()
		message, err = strings.TrimSpace(string(output)), runErr
	} else {
		container := postgresDockerContainer()
		// Copy dump into the container then restore.
		remote := "/tmp/" + filepath.Base(path)
		if out, copyErr := exec.CommandContext(ctx, "docker", "cp", path, container+":"+remote).CombinedOutput(); copyErr != nil {
			return "", fmt.Errorf("docker cp to %s failed (set NORIX_PG_DOCKER to your Postgres container, or install psql / NORIX_PSQL): %w (%s); also: %v", container, copyErr, strings.TrimSpace(string(out)), lookPathErr)
		}
		output, runErr := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", container, "psql", "-U", "norix", "-d", "norix"}, restoreArgs(remote)...)...).CombinedOutput()
		message, err = strings.TrimSpace(string(output)), runErr
		if err == nil && message == "" {
			message = fmt.Sprintf("restored via docker container %s", container)
		}
	}
	if err != nil {
		return message, err
	}
	// The dump has no grants and may come from an older version: without this the runtime
	// roles cannot read the restored tables (#365).
	return message, Migrate(dsn)
}

func RestorePostgresBackup(ctx context.Context, pool *pgxpool.Pool, tenantID, backupID string) (_ Backup, err error) {
	finish := panelTasks.start(tenantID, "panel_restore")
	defer func() { finish(err) }()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Backup{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Backup{}, err
	}
	var backup Backup
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, filename, size_bytes, status, message, created_by, created_at, remote, COALESCE(destination_id::text, '')
		FROM backups WHERE id = $1::uuid`, backupID).Scan(
		&backup.ID, &backup.OrganizationID, &backup.Filename, &backup.SizeBytes, &backup.Status, &backup.Message, &backup.CreatedBy, &backup.CreatedAt, &backup.Remote, &backup.destination,
	)
	if err != nil {
		return Backup{}, fmt.Errorf("backup not found")
	}
	if err := tx.Commit(ctx); err != nil {
		return Backup{}, err
	}

	if backup.Status == "failed" || backup.Filename == "" {
		return backup, fmt.Errorf("backup file is not available (status=%s)", backup.Status)
	}
	path, err := BackupFile(ctx, pool, tenantID, backup)
	if err != nil {
		return backup, fmt.Errorf("the file of the backup is not on this server (set NORIX_BACKUP_DIR to the directory used when it was created): %w", err)
	}
	message, restoreErr := RestoreDump(ctx, path)
	status := "restored"
	// Open connections remember the types of the old tables and fail with "cache lookup failed" (#592).
	pool.Reset()
	if restoreErr != nil {
		// The file is still good: "failed" would block another try and the download.
		status = backup.Status
		message = fmt.Sprintf("restore failed: %v (%s)", restoreErr, message)
	}

	tx2, err := pool.Begin(ctx)
	if err != nil {
		return Backup{}, err
	}
	defer tx2.Rollback(ctx)
	if err := WithTenant(ctx, tx2, tenantID); err != nil {
		return Backup{}, err
	}
	_, _ = tx2.Exec(ctx, `UPDATE backups SET status = $2, message = $3 WHERE id = $1::uuid`, backupID, status, message)
	_ = tx2.Commit(ctx)
	backup.Status = status
	backup.Message = message
	if restoreErr != nil {
		return backup, restoreErr
	}
	return backup, nil
}

func HasRecentAlert(ctx context.Context, pool *pgxpool.Pool, tenantID, kind, resourceType, resourceID string, within time.Duration) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return false, err
	}
	var exists bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM ops_alert_events
			WHERE kind = $1 AND resource_type = $2 AND resource_id = $3
			  AND created_at > NOW() - make_interval(secs => $4::double precision)
		)`, kind, resourceType, resourceID, within.Seconds(),
	).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

func InsertAlert(ctx context.Context, pool *pgxpool.Pool, tenantID, kind, severity, message, resourceType, resourceID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
		VALUES ($1::uuid, $2, $3, $4, $5, $6)`,
		tenantID, kind, severity, message, resourceType, resourceID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ListAlerts(ctx context.Context, pool *pgxpool.Pool, tenantID string, limit int32) ([]AlertEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id, kind, severity, message, resource_type, resource_id, delivered, created_at
		FROM ops_alert_events ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AlertEvent, 0)
	for rows.Next() {
		var item AlertEvent
		if err := rows.Scan(&item.ID, &item.Kind, &item.Severity, &item.Message, &item.ResourceType, &item.ResourceID, &item.Delivered, &item.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func MarkAlertsDelivered(ctx context.Context, pool *pgxpool.Pool, tenantID string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE ops_alert_events SET delivered = TRUE WHERE id = ANY($1::bigint[])`, ids)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
