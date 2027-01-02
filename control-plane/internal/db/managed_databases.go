package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type ManagedDatabase struct {
	ID              string
	OrganizationID  string
	ProjectID       string
	EnvironmentID   string
	EnvironmentName string
	Engine          string
	Name            string
	Status          string
	NodeID          string
	VolumePath      string
	BackupSchedule  string
	LastBackupAt    *time.Time
	BackupKeep      int32
	NextBackupAt    *time.Time
	HostPort        int32
	ContainerID     string
	ConnectionURI   string
	LastError       string
	MemoryLimitMB   int64 // 0: without a limit
}

func engineFromString(engine string) (string, error) {
	return NormalizeManagedEngine(engine)
}

// NormalizeManagedEngine validates the S10 1-click catalog.
func NormalizeManagedEngine(engine string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "mysql", "mariadb", "redis", "mongodb":
		return strings.ToLower(strings.TrimSpace(engine)), nil
	default:
		return "", fmt.Errorf("unsupported database engine")
	}
}

// CatalogImageForEngine returns the default container image for a managed DB.
func CatalogImageForEngine(engine string) (string, error) {
	engine, err := NormalizeManagedEngine(engine)
	if err != nil {
		return "", err
	}
	switch engine {
	case "postgres":
		return "postgres:16-alpine", nil
	case "mysql":
		return "mysql:8.4", nil
	case "mariadb":
		return "mariadb:11.8", nil
	case "redis":
		return "redis:7-alpine", nil
	case "mongodb":
		return "mongo:7", nil
	default:
		return "", fmt.Errorf("unsupported database engine")
	}
}

// DefaultBackupPath builds a local backup artifact path (S10).
func DefaultBackupPath(volumePath, databaseID string) string {
	base := strings.TrimSpace(volumePath)
	if base == "" {
		base = "/var/lib/norix/dbs"
	}
	id := strings.TrimSpace(databaseID)
	if id == "" {
		id = "db"
	}
	return fmt.Sprintf("%s/backups/%s-%d.dump", base, id, time.Now().UTC().Unix())
}

func CreateManagedDatabase(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, environmentID, engine, name, backupSchedule string, memoryLimitMB int64) (ManagedDatabase, error) {
	engine, err := engineFromString(engine)
	if err != nil {
		return ManagedDatabase{}, err
	}
	backupSchedule, nextBackup, err := backupPlan(backupSchedule)
	if err != nil {
		return ManagedDatabase{}, err
	}
	if err := checkDatabaseMemory(memoryLimitMB); err != nil {
		return ManagedDatabase{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" || projectID == "" {
		return ManagedDatabase{}, fmt.Errorf("project and name are required")
	}
	if engine == "mongodb" {
		return ManagedDatabase{}, fmt.Errorf("Norix does not create MongoDB databases: this is not implemented; use postgres, mysql, mariadb or redis")
	}
	password := randomPassword(24)
	secret, err := buildManagedSecret(engine, name, password)
	if err != nil {
		return ManagedDatabase{}, err
	}
	secretEnc, secretNonce, err := encryptManagedSecret(secret)
	if err != nil {
		return ManagedDatabase{}, fmt.Errorf("encrypt connection secret (set NORIX_BUILD_SECRETS_KEY): %w", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return ManagedDatabase{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return ManagedDatabase{}, err
	}
	environmentID, err = ResolveWorkloadEnvironmentID(ctx, tx, projectID, environmentID, "")
	if err != nil {
		return ManagedDatabase{}, err
	}
	var item ManagedDatabase
	var lastBackup *time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO managed_databases (organization_id, project_id, engine, name, status, volume_path,
		                               connection_secret_enc, connection_secret_nonce, backup_schedule, backup_next_at, environment_id, memory_limit_mb)
		VALUES ($1::uuid, $2::uuid, $3, $4, 'provisioning', $5, $6, $7, $8, $9, $10::uuid, $11)
		RETURNING id::text, organization_id::text, project_id::text, environment_id::text, (SELECT e.name FROM environments e WHERE e.id = environment_id) AS environment_name, engine, name, status,
		          COALESCE(node_id::text, ''), volume_path, backup_schedule, last_backup_at,
		          COALESCE(host_port, 0), COALESCE(container_id, ''), COALESCE(connection_uri, ''), COALESCE(last_error, ''), backup_keep, backup_next_at, memory_limit_mb`,
		tenantID, projectID, engine, name, fmt.Sprintf("docker:%s", ManagedDBVolumeName("pending")),
		secretEnc, secretNonce, backupSchedule, nextBackup, environmentID, memoryLimitMB,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.EnvironmentID, &item.EnvironmentName, &item.Engine, &item.Name, &item.Status,
		&item.NodeID, &item.VolumePath, &item.BackupSchedule, &lastBackup,
		&item.HostPort, &item.ContainerID, &item.ConnectionURI, &item.LastError, &item.BackupKeep, &item.NextBackupAt, &item.MemoryLimitMB,
	)
	if err != nil {
		return ManagedDatabase{}, fmt.Errorf("create managed database: %w", err)
	}
	item.LastBackupAt = lastBackup
	item.VolumePath = "docker:" + ManagedDBVolumeName(item.ID)
	_, _ = tx.Exec(ctx, `UPDATE managed_databases SET volume_path = $2 WHERE id = $1::uuid`, item.ID, item.VolumePath)
	if err := tx.Commit(ctx); err != nil {
		return ManagedDatabase{}, err
	}
	return item, nil
}

func ListManagedDatabases(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) ([]ManagedDatabase, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	query := `
		SELECT id::text, organization_id::text, project_id::text, environment_id::text, (SELECT e.name FROM environments e WHERE e.id = environment_id) AS environment_name, engine, name, status,
		       COALESCE(node_id::text, ''), volume_path, backup_schedule, last_backup_at,
		       COALESCE(host_port, 0), COALESCE(container_id, ''), COALESCE(connection_uri, ''), COALESCE(last_error, ''), backup_keep, backup_next_at, memory_limit_mb
		FROM managed_databases WHERE organization_id = $1::uuid`
	args := []any{tenantID}
	if projectID != "" {
		query += ` AND project_id = $2::uuid`
		args = append(args, projectID)
	}
	query += ` ORDER BY name`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ManagedDatabase, 0)
	for rows.Next() {
		var item ManagedDatabase
		var lastBackup *time.Time
		if err := rows.Scan(
			&item.ID, &item.OrganizationID, &item.ProjectID, &item.EnvironmentID, &item.EnvironmentName, &item.Engine, &item.Name, &item.Status,
			&item.NodeID, &item.VolumePath, &item.BackupSchedule, &lastBackup,
			&item.HostPort, &item.ContainerID, &item.ConnectionURI, &item.LastError, &item.BackupKeep, &item.NextBackupAt, &item.MemoryLimitMB,
		); err != nil {
			return nil, err
		}
		item.LastBackupAt = lastBackup
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

// DeleteManagedDatabase soft-deletes: marks status=deleting so the agent gets action=stop,
// then the row is purged when the agent reports stopped (or immediately if never assigned).
func DeleteManagedDatabase(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string) (ManagedDatabase, error) {
	item, err := GetManagedDatabase(ctx, pool, tenantID, databaseID)
	if err != nil {
		return ManagedDatabase{}, fmt.Errorf("managed database not found")
	}
	if item.Status == "deleting" {
		return item, nil
	}

	// Never pinned / no container — hard delete now.
	if strings.TrimSpace(item.NodeID) == "" && strings.TrimSpace(item.ContainerID) == "" {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return ManagedDatabase{}, err
		}
		defer tx.Rollback(ctx)
		if err := WithTenant(ctx, tx, tenantID); err != nil {
			return ManagedDatabase{}, err
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM managed_databases
			WHERE id = $1::uuid AND organization_id = $2::uuid`, databaseID, tenantID)
		if err != nil {
			return ManagedDatabase{}, err
		}
		if tag.RowsAffected() == 0 {
			return ManagedDatabase{}, fmt.Errorf("managed database not found")
		}
		if err := tx.Commit(ctx); err != nil {
			return ManagedDatabase{}, err
		}
		return ManagedDatabase{}, nil
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return ManagedDatabase{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return ManagedDatabase{}, err
	}
	if _, _, _, _, err := lockDatabase(ctx, tx, databaseID); err != nil {
		return ManagedDatabase{}, err
	}
	replicas, err := managedReplicas(ctx, tx, databaseID)
	if err != nil {
		return ManagedDatabase{}, err
	}
	if len(replicas) > 0 {
		return ManagedDatabase{}, managedOperationError("this database also has data on %s: remove that copy first", replicas[0].NodeName)
	}
	var out ManagedDatabase
	var lastBackup *time.Time
	err = tx.QueryRow(ctx, `
		UPDATE managed_databases SET status = 'deleting', last_error = '', updated_at = NOW()
		WHERE id = $1::uuid AND organization_id = $2::uuid
		RETURNING id::text, organization_id::text, project_id::text, environment_id::text, (SELECT e.name FROM environments e WHERE e.id = environment_id) AS environment_name, engine, name, status,
		          COALESCE(node_id::text, ''), volume_path, backup_schedule, last_backup_at,
		          COALESCE(host_port, 0), COALESCE(container_id, ''), COALESCE(connection_uri, ''), COALESCE(last_error, ''), backup_keep, backup_next_at, memory_limit_mb`,
		databaseID, tenantID,
	).Scan(
		&out.ID, &out.OrganizationID, &out.ProjectID, &out.EnvironmentID, &out.EnvironmentName, &out.Engine, &out.Name, &out.Status,
		&out.NodeID, &out.VolumePath, &out.BackupSchedule, &lastBackup,
		&out.HostPort, &out.ContainerID, &out.ConnectionURI, &out.LastError, &out.BackupKeep, &out.NextBackupAt, &out.MemoryLimitMB,
	)
	if err != nil {
		return ManagedDatabase{}, fmt.Errorf("managed database not found")
	}
	out.LastBackupAt = lastBackup
	return out, tx.Commit(ctx)
}

// EnsureProvisioningDatabases gives the new databases to a node that can run them. Only one node gets each
// one: two would start two empty copies.
func EnsureProvisioningDatabases(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE managed_databases SET node_id = $2::uuid, updated_at = NOW()
		WHERE organization_id = $1::uuid
		  AND status = 'provisioning'
		  AND node_id IS NULL
		  AND id IN (
			SELECT m.id FROM managed_databases m CROSS JOIN LATERAL (
				-- One without room waits for another node only if there is one with room (#832).
				SELECT n.id, n.memory_total_mb = 0 OR n.memory_total_mb - `+databaseMemorySQL+` - `+appMemorySQL+` >= m.memory_limit_mb AS room, n.status
				FROM nodes n WHERE (n.docker_socket OR n.containerd_socket) AND NOT n.cordoned AND NOT n.draining
			) o WHERE m.node_id IS NULL AND m.status = 'provisioning' GROUP BY m.id
			HAVING bool_or(o.id = $2::uuid AND (o.room OR m.memory_limit_mb = 0))
			    OR bool_or(o.id = $2::uuid) AND NOT bool_or(o.room AND o.status = 'online'))`,
		tenantID, nodeID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

func randomPassword(length int) string {
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("norix-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)[:length]
}
