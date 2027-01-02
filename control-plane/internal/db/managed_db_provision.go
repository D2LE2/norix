package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ManagedConnSecret is stored encrypted for managed databases (#20).
type ManagedConnSecret struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Database string `json:"database,omitempty"`
}

// DesiredManagedDatabase is sent to the agent to run an engine container.
type DesiredManagedDatabase struct {
	ID              string
	ProjectID       string
	NetworkName     string // empty: the network of the project
	Name            string
	Engine          string
	Image           string
	EnvVars         map[string]string
	Command         []string
	HostPort        int32
	ContainerPort   int32
	VolumeName      string
	VolumeMountPath string
	Action          string
	// Backup or restore in progress (#511).
	Operation     string
	OperationID   string
	BackupFile    string
	TransferURL   string
	TransferError string
	// Files of old backups (#522).
	DeleteBackupFiles []string
	Replication       *DesiredReplication // nil: it has no replica (#738)
	MemoryLimitMB     int64
}

// ObservedManagedDatabase is reported by the agent after reconcile.
type ObservedManagedDatabase struct {
	ID          string
	Status      string
	ContainerID string
	Message     string
	HostPort    int32

	OperationID     string
	OperationStatus string // running | done | failed
	OperationError  string
	OperationSize   int64

	DeletedBackupFiles []string
	Replication        *ObservedReplication
}

func ManagedDBContainerName(id string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(id), "-", "")
	if len(clean) > 12 {
		clean = clean[:12]
	}
	return "norix-mdb-" + clean
}

func ManagedDBVolumeName(id string) string {
	return ManagedDBContainerName(id) + "-data"
}

func buildManagedSecret(engine, name, password string) (ManagedConnSecret, error) {
	switch engine {
	case "postgres", "mysql", "mariadb":
		return ManagedConnSecret{User: "norix", Password: password, Database: sanitizeDBName(name)}, nil
	case "redis":
		return ManagedConnSecret{Password: password, Database: "0"}, nil
	default:
		return ManagedConnSecret{}, fmt.Errorf("engine %q not provisioned yet", engine)
	}
}

const redactedPassword = "******"

// managedURI is the address for the apps of the same project: the agent puts the database in the
// private network of the project, where the name of its container resolves (#512).
func managedURI(engine, id, name, password string) string {
	host := ManagedDBContainerName(id)
	switch engine {
	case "postgres":
		return fmt.Sprintf("postgres://norix:%s@%s:5432/%s?sslmode=disable", password, host, sanitizeDBName(name))
	case "mysql", "mariadb": // the libraries know both with this name
		return fmt.Sprintf("mysql://norix:%s@%s:3306/%s", password, host, sanitizeDBName(name))
	case "redis":
		// With the user: redis-cli rejects an empty one.
		return fmt.Sprintf("redis://default:%s@%s:6379/0", password, host)
	default:
		return ""
	}
}

// RevealManagedDatabaseURI returns the address with its password and writes an audit event (#512).
func RevealManagedDatabaseURI(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string, actor AuditActor) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return "", err
	}
	var engine, name string
	var enc, nonce []byte
	err = tx.QueryRow(ctx, `
		SELECT engine, name, connection_secret_enc, connection_secret_nonce
		FROM managed_databases WHERE id = $1::uuid`, databaseID).Scan(&engine, &name, &enc, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("managed database not found")
	}
	if err != nil {
		return "", err
	}
	secret, err := DecryptManagedSecret(enc, nonce)
	if err != nil {
		return "", err
	}
	if err := writeAudit(ctx, tx, tenantID, "database.uri_revealed", "managed_database", databaseID, actor, map[string]string{"name": name}); err != nil {
		return "", err
	}
	return managedURI(engine, databaseID, name, secret.Password), tx.Commit(ctx)
}

func sanitizeDBName(name string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			return r
		default:
			return '_'
		}
	}, strings.TrimSpace(name))
	if out == "" {
		return "norix"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func engineRuntimeSpec(engine, name, password string) (image string, env map[string]string, cmd []string, containerPort int32, mountPath string, err error) {
	image, err = CatalogImageForEngine(engine)
	if err != nil {
		return "", nil, nil, 0, "", err
	}
	dbName := sanitizeDBName(name)
	env = map[string]string{}
	switch engine {
	case "postgres":
		env["POSTGRES_USER"] = "norix"
		env["POSTGRES_PASSWORD"] = password
		env["POSTGRES_DB"] = dbName
		return image, env, nil, 5432, "/var/lib/postgresql/data", nil
	case "mysql", "mariadb":
		env["MYSQL_USER"] = "norix"
		env["MYSQL_PASSWORD"] = password
		env["MYSQL_DATABASE"] = dbName
		env["MYSQL_ROOT_PASSWORD"] = password
		return image, env, nil, 3306, "/var/lib/mysql", nil
	case "redis":
		// The password goes in the environment and reaches Redis through its stdin, so it is not in
		// the arguments of any process (#370). redis-cli reads REDISCLI_AUTH by itself.
		env["REDISCLI_AUTH"] = password
		cmd = []string{"sh", "-c", "exec docker-entrypoint.sh redis-server - --appendonly yes <<EOF\nrequirepass $REDISCLI_AUTH\nEOF"}
		return image, env, cmd, 6379, "/data", nil
	default:
		return "", nil, nil, 0, "", fmt.Errorf("engine %q not provisioned yet", engine)
	}
}

func encryptManagedSecret(secret ManagedConnSecret) (enc, nonce []byte, err error) {
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(secret)
	if err != nil {
		return nil, nil, err
	}
	return secrets.Encrypt(key, raw)
}

func DecryptManagedSecret(enc, nonce []byte) (ManagedConnSecret, error) {
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return ManagedConnSecret{}, err
	}
	plain, err := secrets.Decrypt(key, enc, nonce)
	if err != nil {
		return ManagedConnSecret{}, err
	}
	var secret ManagedConnSecret
	if err := json.Unmarshal(plain, &secret); err != nil {
		return ManagedConnSecret{}, err
	}
	return secret, nil
}

type managedDBRow struct {
	Generation                                               int64
	ID, ProjectID, Engine, Name, Status, NetworkName, Volume string
	HostPort                                                 int32
	MemoryLimitMB                                            int64
	Enc, Nonce                                               []byte
}

// ListDesiredManagedDatabasesForNode returns engine containers this node should run. First, the node
// takes the new databases that have no node.
func ListDesiredManagedDatabasesForNode(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) ([]DesiredManagedDatabase, error) {
	if _, err := EnsureProvisioningDatabases(ctx, pool, tenantID, nodeID); err != nil {
		return nil, fmt.Errorf("take new databases: %w", err)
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
		SELECT id::text, project_id::text, engine, name, status, COALESCE(host_port, 0),
		       connection_secret_enc, connection_secret_nonce,
		       (SELECT `+environmentNetworkSQL+` FROM environments e WHERE e.id = environment_id), volume_name, role_generation, memory_limit_mb
		FROM managed_databases
		WHERE organization_id = $1::uuid
		  -- One without a node runs nowhere yet, so any node can confirm that it is deleted.
		  AND (node_id = $2::uuid OR (node_id IS NULL AND status = 'deleting'))
		  AND status IN ('provisioning', 'ready', 'failed', 'backing_up', 'restoring', 'deleting')
		  AND engine IN ('postgres', 'mysql', 'mariadb', 'redis')
		ORDER BY created_at`, tenantID, nodeID)
	if err != nil {
		return nil, err
	}
	var pending []managedDBRow
	for rows.Next() {
		var row managedDBRow
		if err := rows.Scan(&row.ID, &row.ProjectID, &row.Engine, &row.Name, &row.Status, &row.HostPort, &row.Enc, &row.Nonce, &row.NetworkName, &row.Volume, &row.Generation, &row.MemoryLimitMB); err != nil {
			rows.Close()
			return nil, err
		}
		pending = append(pending, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	replicas, err := desiredReplicas(ctx, tx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("replicas of the node: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	out := make([]DesiredManagedDatabase, 0, len(pending)+len(replicas))
	for _, row := range pending {
		if row.Status == "deleting" {
			item := DesiredManagedDatabase{
				ID: row.ID, ProjectID: row.ProjectID, Name: row.Name, Engine: row.Engine,
				HostPort: row.HostPort, Action: "stop",
			}
			if row.Generation > 0 { // it had a replica: without this, the order looks like an old one
				item.Replication = &DesiredReplication{Generation: row.Generation}
			}
			out = append(out, item)
			continue
		}
		secret, err := DecryptManagedSecret(row.Enc, row.Nonce)
		if err != nil || secret.Password == "" {
			continue
		}
		hostPort := row.HostPort
		tx2, err := pool.Begin(ctx)
		if err != nil {
			continue
		}
		if err := WithTenant(ctx, tx2, tenantID); err != nil {
			_ = tx2.Rollback(ctx)
			continue
		}
		if HostPortNeedsRealloc(hostPort) {
			if hostPort, err = allocateHostPort(ctx, tx2); err != nil {
				_ = tx2.Rollback(ctx)
				continue
			}
		}
		// A plan that ran at the same time may have saved a port first: keep that one.
		if err := tx2.QueryRow(ctx, `
			UPDATE managed_databases SET
				host_port = CASE WHEN host_port BETWEEN $4 AND $5 THEN host_port ELSE $2 END,
				updated_at = NOW()
			-- A replica may have taken its place since the list above.
			WHERE id = $1::uuid AND node_id = $3::uuid AND status <> 'deleting'
			RETURNING host_port`, row.ID, hostPort, nodeID, HostPortMin, HostPortMax).Scan(&hostPort); err != nil {
			_ = tx2.Rollback(ctx)
			continue
		}
		item := DesiredManagedDatabase{ID: row.ID}
		if err := attachManagedOperation(ctx, tx2, &item); err != nil {
			_ = tx2.Rollback(ctx)
			return nil, fmt.Errorf("operation of database %s: %w", row.ID, err)
		}
		if err := attachDeletedBackups(ctx, tx2, &item, nodeID); err != nil {
			_ = tx2.Rollback(ctx)
			return nil, fmt.Errorf("old backups of database %s: %w", row.ID, err)
		}
		if err := attachReplication(ctx, tx2, &item); err != nil {
			_ = tx2.Rollback(ctx)
			return nil, fmt.Errorf("replica of database %s: %w", row.ID, err)
		}
		if err := tx2.Commit(ctx); err != nil {
			return nil, err
		}

		image, env, cmd, cport, mount, err := engineRuntimeSpec(row.Engine, row.Name, secret.Password)
		if err != nil {
			continue
		}
		item.NetworkName = row.NetworkName
		item.ProjectID, item.Name, item.Engine, item.Image = row.ProjectID, row.Name, row.Engine, image
		item.EnvVars, item.Command, item.HostPort, item.ContainerPort = env, cmd, hostPort, cport
		item.VolumeName, item.VolumeMountPath, item.Action = ManagedDBVolumeName(row.ID), mount, "run"
		item.MemoryLimitMB = row.MemoryLimitMB
		if row.Volume != "" {
			item.VolumeName = row.Volume
		}
		out = append(out, item)
	}
	return append(out, replicas...), nil
}

// ApplyObservedManagedDatabases updates status / container / connection URI from agent reports.
func ApplyObservedManagedDatabases(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, observed []ObservedManagedDatabase) error {
	for _, item := range observed {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		if err := WithTenant(ctx, tx, tenantID); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		handled, err := applyReplication(ctx, tx, tenantID, id, nodeID, item)
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("replica of database %s: %w", id, err)
		}
		if handled {
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			continue
		}
		var engine, name, currentStatus string
		var hostPort int32
		err = tx.QueryRow(ctx, `
			SELECT engine, name, status, COALESCE(host_port, 0)
			FROM managed_databases
			WHERE id = $1::uuid AND (node_id IS NULL OR node_id = $2::uuid) FOR UPDATE`, id, nodeID).Scan(&engine, &name, &currentStatus, &hostPort)
		if err != nil {
			_ = tx.Rollback(ctx)
			continue
		}
		obsStatus := strings.ToLower(strings.TrimSpace(item.Status))
		if currentStatus == "deleting" {
			// Agent stop reports "stopped"; also purge on failed so deletes are not stuck.
			if obsStatus == "stopped" || obsStatus == "failed" || obsStatus == "" {
				_, err = tx.Exec(ctx, `DELETE FROM managed_databases WHERE id = $1::uuid AND status = 'deleting'`, id)
				if err != nil {
					_ = tx.Rollback(ctx)
					return err
				}
				if err := tx.Commit(ctx); err != nil {
					return err
				}
				continue
			}
			_ = tx.Rollback(ctx)
			continue
		}
		if item.HostPort > 0 {
			hostPort = item.HostPort
		}
		status := obsStatus
		if status == "" {
			status = "failed"
		}
		// Agent may report "stopped" for non-deleting rows; map to failed rather than violate CHECK.
		if status == "stopped" {
			status = "failed"
		}
		redacted := ""
		if status == "ready" {
			redacted = managedURI(engine, id, name, redactedPassword)
		}
		// The container can be stopped on purpose during a restore, so the operation decides.
		operationStatus, err := applyManagedOperation(ctx, tx, id, item)
		if err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if operationStatus != "" {
			status = operationStatus
		}
		if err := applyDeletedBackups(ctx, tx, id, nodeID, item.DeletedBackupFiles); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE managed_databases SET
				status = $2,
				container_id = $3,
				host_port = $4,
				connection_uri = CASE WHEN $5 <> '' THEN $5 ELSE connection_uri END,
				last_error = $6,
				updated_at = NOW()
			WHERE id = $1::uuid AND status <> 'deleting'`,
			id, status, strings.TrimSpace(item.ContainerID), hostPort, redacted, truncate(item.Message, 500),
		)
		if err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}
