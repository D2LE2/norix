package db

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// replicaLate is how long a replica can be without news before Norix tells people.
const replicaLate = 5 * time.Minute

// ManagedReplica is a live copy of a PostgreSQL database on another node, or what is left of the main
// one after its replica took its place (#738).
type ManagedReplica struct {
	ID, NodeID, NodeName, Status, LastError, SwitchError, VolumeName string
	Connected, Stopped                                               bool
	BehindBytes                                                      int64
	SafeUntil                                                        *time.Time
	CreatedAt                                                        time.Time
	holdsPrimary                                                     bool
}

// DesiredReplication is what a node has to be for a database with a replica.
type DesiredReplication struct {
	Role, Host, Password, Certificate, PrivateKey, Slot, Image string
	Generation, RequiredLSN                                    int64
	Port                                                       int32
}

// ObservedReplication is what a node says about its role.
type ObservedReplication struct {
	State, Error                           string
	Generation, LSN, ConfirmedLSN, TakenAt int64
	Connected, TooLate                     bool
}

type replicaSecret struct {
	Password    string `json:"password"`
	Certificate string `json:"certificate"`
	PrivateKey  string `json:"private_key"`
}

func newReplicaSecret() (secret replicaSecret, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return secret, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return secret, err
	}
	template := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "norix-replica"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(20, 0, 0),
		IsCA: true, BasicConstraintsValid: true,
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return secret, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return secret, err
	}
	return replicaSecret{
		Password:    randomPassword(40),
		Certificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate})),
		PrivateKey:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})),
	}, nil
}

const replicaColumns = `r.id::text, r.node_id::text, n.name, r.status, r.last_error, r.volume_name, r.connected, r.stopped, r.behind_bytes, r.safe_until, r.created_at, r.holds_primary, r.switch_error`

func scanReplica(row pgx.CollectableRow) (r ManagedReplica, err error) {
	return r, row.Scan(&r.ID, &r.NodeID, &r.NodeName, &r.Status, &r.LastError, &r.VolumeName, &r.Connected, &r.Stopped, &r.BehindBytes, &r.SafeUntil, &r.CreatedAt, &r.holdsPrimary, &r.SwitchError)
}

func managedReplicas(ctx context.Context, tx pgx.Tx, databaseID string) ([]ManagedReplica, error) {
	rows, err := tx.Query(ctx, `SELECT `+replicaColumns+` FROM managed_database_replicas r JOIN nodes n ON n.id = r.node_id
		WHERE r.database_id = $1::uuid ORDER BY r.created_at`, databaseID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanReplica)
}

// ListManagedReplicas returns the replica of a database, and the old main ones that Norix stopped.
func ListManagedReplicas(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string) (out []ManagedReplica, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		out, err = managedReplicas(ctx, tx, databaseID)
		return err
	})
	return out, err
}

// lockDatabase also makes the changes of role of a database wait for each other.
func lockDatabase(ctx context.Context, tx pgx.Tx, databaseID string) (engine, status, nodeID, name string, err error) {
	err = tx.QueryRow(ctx, `SELECT engine, status, COALESCE(node_id::text, ''), name FROM managed_databases WHERE id = $1::uuid FOR UPDATE`, databaseID).
		Scan(&engine, &status, &nodeID, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		err = fmt.Errorf("managed database not found")
	}
	return engine, status, nodeID, name, err
}

func changeRoles(ctx context.Context, tx pgx.Tx, databaseID string) error {
	_, err := tx.Exec(ctx, `UPDATE managed_databases SET role_generation = role_generation + 1, updated_at = NOW() WHERE id = $1::uuid`, databaseID)
	return err
}

// AddManagedReplica makes a live copy on nodeID, or on a node that Norix chooses.
func AddManagedReplica(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID, nodeID string, actor AuditActor) (ManagedReplica, error) {
	secret, err := newReplicaSecret()
	if err != nil {
		return ManagedReplica{}, err
	}
	plain, err := json.Marshal(secret)
	if err != nil {
		return ManagedReplica{}, err
	}
	ciphertext, nonce, err := sealVariableValue(string(plain))
	if err != nil {
		return ManagedReplica{}, err
	}
	var replica ManagedReplica
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		port, err := allocateHostPort(ctx, tx) // before the lock of the row: see lockHostPorts
		if err != nil {
			return err
		}
		engine, status, primary, name, err := lockDatabase(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		if engine != "postgres" {
			return managedOperationError("only PostgreSQL databases can have a replica")
		}
		if status != "ready" || primary == "" {
			return managedOperationError("the database is not ready (status: %s)", status)
		}
		existing, err := managedReplicas(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		for _, r := range existing {
			if r.Status != "removing" && r.Status != "old_primary" || r.holdsPrimary {
				return managedOperationError("this database already has a replica, on %s", r.NodeName)
			}
		}
		if nodeID, err = nodeForReplica(ctx, tx, primary, nodeID); err != nil {
			return err
		}
		for _, r := range existing {
			if r.NodeID != nodeID {
				continue
			}
			if !r.Stopped {
				return managedOperationError("%s still has to stop its old copy of this database; wait until it answers, or choose another server", r.NodeName)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM managed_database_replicas WHERE id = $1::uuid`, r.ID); err != nil {
				return err
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO managed_database_replicas (organization_id, database_id, node_id, volume_name, port, secret_ciphertext, secret_nonce)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7) RETURNING id::text`,
			tenantID, databaseID, nodeID, ManagedDBVolumeName(databaseID)+"-"+randomPassword(8), port, ciphertext, nonce).Scan(&id); err != nil {
			return err
		}
		if err := changeRoles(ctx, tx, databaseID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+replicaColumns+` FROM managed_database_replicas r JOIN nodes n ON n.id = r.node_id WHERE r.id = $1::uuid`, id)
		if err != nil {
			return err
		}
		if replica, err = pgx.CollectExactlyOneRow(rows, scanReplica); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "database.replica_added", "managed_database", databaseID, actor, map[string]string{"name": name, "node": replica.NodeName})
	})
	return replica, err
}

// nodeForReplica checks the chosen node, or chooses one. The copy goes through the private network, so
// both nodes have to be in it.
func nodeForReplica(ctx context.Context, tx pgx.Tx, primary, chosen string) (string, error) {
	if chosen == primary {
		return "", managedOperationError("the replica has to be on another server: on the same one, both would be lost together")
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, name, status = 'online' AND NOT cordoned AND NOT draining AND (docker_socket OR containerd_socket),
		       network_status = 'ready' AND wg_address <> ''
		FROM nodes WHERE $2 = '' OR id::text IN ($1, $2) ORDER BY disk_free_mb DESC, name`, primary, chosen)
	if err != nil {
		return "", err
	}
	type candidate struct {
		id, name       string
		usable, joined bool
	}
	nodes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (n candidate, err error) {
		return n, row.Scan(&n.id, &n.name, &n.usable, &n.joined)
	})
	if err != nil {
		return "", err
	}
	const outside = "%s is not in the private network of the servers, and the copy goes through it. Networks says what is missing"
	var primaryOutside error
	picked, problem := "", managedOperationError("a replica needs another server, and this organization has only one that can run it. Connect another one first")
	if chosen != "" {
		problem = managedOperationError("that server does not exist")
	}
	for _, node := range nodes {
		switch {
		case node.id == primary && !node.joined:
			primaryOutside = managedOperationError(outside, node.name)
		case node.id == primary || picked != "":
		case !node.usable:
			if chosen != "" {
				problem = managedOperationError("%s cannot receive new things now: it is off, paused or without Docker", node.name)
			}
		case !node.joined:
			problem = managedOperationError(outside, node.name)
		default:
			if err := refusePanelServer(ctx, tx, node.id); err != nil {
				problem = managedOperationError("%s", err)
				continue
			}
			picked = node.id
		}
	}
	if picked == "" {
		return "", problem
	}
	return picked, primaryOutside
}

// RemoveManagedReplica also gives up a change of primary that did not end: the main database starts again. If
// the replica already had the order to take its place, only after its node says that it stopped.
// Of an old main one, it only forgets it: its data stays on its node.
func RemoveManagedReplica(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID, replicaID string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, _, _, name, err := lockDatabase(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		existing, err := managedReplicas(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		for _, r := range existing {
			if r.ID != replicaID {
				continue
			}
			if r.Status == "old_primary" {
				if !r.Stopped {
					return managedOperationError("%s has not confirmed that it stopped its old copy. Norix has to tell it when it answers", r.NodeName)
				}
				_, err := tx.Exec(ctx, `DELETE FROM managed_database_replicas WHERE id = $1::uuid`, r.ID)
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE managed_database_replicas SET status = 'removing', port = 0, secret_ciphertext = NULL, secret_nonce = NULL, connected = FALSE, last_error = '',
				       holds_primary = (status = 'promoting') OR holds_primary
				WHERE id = $1::uuid`, r.ID); err != nil {
				return err
			}
			if err := changeRoles(ctx, tx, databaseID); err != nil {
				return err
			}
			return writeAudit(ctx, tx, tenantID, "database.replica_removed", "managed_database", databaseID, actor, map[string]string{"name": name, "node": r.NodeName})
		}
		return fmt.Errorf("replica not found")
	})
}

// PromoteManagedReplica makes the replica the main database. If the main one answers, Norix stops it first
// and waits until the replica has all its data. If it does not, primaryIsLost is the word of a person that
// it will not write again: two nodes alone cannot know if a server is off or only without network.
func PromoteManagedReplica(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string, primaryIsLost bool, actor AuditActor) (ManagedReplica, error) {
	var replica ManagedReplica
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, _, primary, name, err := lockDatabase(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		existing, err := managedReplicas(ctx, tx, databaseID)
		if err != nil {
			return err
		}
		for _, r := range existing {
			if r.Status != "removing" && r.Status != "old_primary" {
				replica = r
			}
		}
		if replica.ID == "" {
			return managedOperationError("this database has no replica")
		}
		if replica.Status == "promoting" {
			return nil // it is already on its way
		}
		if replica.SafeUntil == nil {
			return managedOperationError("the replica does not have the data yet")
		}
		var primaryName string
		var online, replicaOnline bool
		if err := tx.QueryRow(ctx, `SELECT p.name, p.status = 'online', r.status = 'online' FROM nodes p, nodes r WHERE p.id = $1::uuid AND r.id = $2::uuid`,
			primary, replica.NodeID).Scan(&primaryName, &online, &replicaOnline); err != nil {
			return err
		}
		if !replicaOnline {
			return managedOperationError("%s, the server of the replica, does not answer", replica.NodeName)
		}
		if !primaryIsLost {
			loss := fmt.Sprintf("The replica has what was written until %s UTC. What came after can be lost.", replica.SafeUntil.UTC().Format("2006-01-02 15:04:05"))
			if !online {
				return managedOperationError("%s, the server of the main database, does not answer. %s Go on only if that server is off or lost: if it only has no network, its apps could still write there, and that data would be lost too", primaryName, loss)
			}
			if !replica.Connected || replica.Status != "ready" {
				return managedOperationError("the replica is not connected to the main database, so it cannot receive its last data. %s", loss)
			}
		}
		status := "stopping_primary"
		if !online {
			status = "promoting"
		}
		if _, err := tx.Exec(ctx, `UPDATE managed_database_replicas SET status = $2, forced = $3, required_lsn = 0, last_error = '', switch_error = '', switch_at = NOW() WHERE id = $1::uuid`,
			replica.ID, status, primaryIsLost); err != nil {
			return err
		}
		replica.Status, replica.LastError, replica.SwitchError = status, "", ""
		if err := changeRoles(ctx, tx, databaseID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "database.replica_promoting", "managed_database", databaseID, actor, map[string]string{
			"name": name, "from": primaryName, "to": replica.NodeName, "primary_is_lost": fmt.Sprint(primaryIsLost),
			"safe_until": replica.SafeUntil.UTC().Format(time.RFC3339),
		})
	})
	return replica, err
}

// attachReplication adds to the plan of the primary what its replica needs. In a change of primary, its
// action is to stay stopped.
func attachReplication(ctx context.Context, tx pgx.Tx, item *DesiredManagedDatabase) error {
	var id, status, host string
	var port int32
	var generation int64
	var ciphertext, nonce []byte
	var held bool
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(r.id::text, ''), COALESCE(r.status, ''), COALESCE(n.wg_address, ''), COALESCE(r.port, 0), d.role_generation, r.secret_ciphertext, r.secret_nonce,
		       EXISTS (SELECT 1 FROM managed_database_replicas h WHERE h.database_id = d.id AND h.holds_primary)
		FROM managed_databases d LEFT JOIN nodes n ON n.id = d.node_id
		LEFT JOIN managed_database_replicas r ON r.database_id = d.id AND r.status NOT IN ('removing', 'old_primary')
		WHERE d.id = $1::uuid`, item.ID).Scan(&id, &status, &host, &port, &generation, &ciphertext, &nonce, &held); err != nil {
		return err
	}
	if held {
		item.Replication = &DesiredReplication{Role: "stop_primary", Generation: generation}
		return nil
	}
	if id == "" {
		if generation > 0 { // it had one: the generation says which order is the last one
			item.Replication = &DesiredReplication{Generation: generation}
		}
		return nil
	}
	if status == "stopping_primary" || status == "promoting" {
		item.Replication = &DesiredReplication{Role: "stop_primary", Generation: generation}
		return nil
	}
	secret, err := openReplicaSecret(ciphertext, nonce)
	if err != nil {
		return err
	}
	item.Replication = &DesiredReplication{
		Role: "primary", Generation: generation, Host: hostOf(host), Port: port, Slot: replicaSlot(id),
		Password: secret.Password, Certificate: secret.Certificate, PrivateKey: secret.PrivateKey,
	}
	return nil
}

func openReplicaSecret(ciphertext, nonce []byte) (secret replicaSecret, err error) {
	plain, err := openVariableValue(ciphertext, nonce)
	if err != nil {
		return secret, fmt.Errorf("open the key of a replica: %w", err)
	}
	return secret, json.Unmarshal([]byte(plain), &secret)
}

func replicaSlot(id string) string { return "norix_" + strings.ReplaceAll(id, "-", "") }

// hostOf removes the length of an address like 10.88.0.1/32.
func hostOf(address string) string {
	if prefix, err := netip.ParsePrefix(address); err == nil {
		return prefix.Addr().String()
	}
	return address
}

// desiredReplicas are the databases of other nodes that this one copies, and the old ones that it must stop.
func desiredReplicas(ctx context.Context, tx pgx.Tx, nodeID string) ([]DesiredManagedDatabase, error) {
	rows, err := tx.Query(ctx, `
		SELECT d.id::text, d.project_id::text, d.name, COALESCE(d.host_port, 0), d.connection_secret_enc, d.connection_secret_nonce,
		       (SELECT `+environmentNetworkSQL+` FROM environments e WHERE e.id = d.environment_id), d.role_generation,
		       r.id::text, r.status, r.volume_name, r.port, r.required_lsn, r.secret_ciphertext, r.secret_nonce, COALESCE(p.wg_address, ''), d.memory_limit_mb
		FROM managed_database_replicas r JOIN managed_databases d ON d.id = r.database_id LEFT JOIN nodes p ON p.id = d.node_id
		WHERE r.node_id = $1::uuid AND NOT r.stopped ORDER BY r.created_at`, nodeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (DesiredManagedDatabase, error) {
		item := DesiredManagedDatabase{Engine: "postgres", Replication: &DesiredReplication{}}
		var enc, nonce, keyEnc, keyNonce []byte
		var id, status, host string
		r := item.Replication
		if err := row.Scan(&item.ID, &item.ProjectID, &item.Name, &item.HostPort, &enc, &nonce, &item.NetworkName, &r.Generation,
			&id, &status, &item.VolumeName, &r.Port, &r.RequiredLSN, &keyEnc, &keyNonce, &host, &item.MemoryLimitMB); err != nil {
			return item, err
		}
		switch status {
		case "old_primary":
			// Every version of the agent knows this one.
			item.Action, item.VolumeName = "stop", ""
			return item, nil
		case "removing":
			item.Action, r.Role = "replica", "remove"
			image, err := CatalogImageForEngine("postgres")
			r.Image = image
			return item, err
		case "promoting":
			r.Role = "promote"
		default:
			r.Role = "replica"
		}
		secret, err := DecryptManagedSecret(enc, nonce)
		if err != nil {
			return item, err
		}
		link, err := openReplicaSecret(keyEnc, keyNonce)
		if err != nil {
			return item, err
		}
		image, env, _, port, mount, err := engineRuntimeSpec("postgres", item.Name, secret.Password)
		if err != nil {
			return item, err
		}
		item.Action, item.EnvVars, item.ContainerPort, item.VolumeMountPath = "replica", env, port, mount
		r.Host, r.Slot, r.Password, r.Certificate, r.Image = hostOf(host), replicaSlot(id), link.Password, link.Certificate, image
		return item, nil
	})
}

// applyReplication saves what a node says about its role. handled: the report is not about a main database
// that runs, so there is nothing else to save from it.
func applyReplication(ctx context.Context, tx pgx.Tx, tenantID, databaseID, nodeID string, item ObservedManagedDatabase) (handled bool, err error) {
	var id, status, replicaNode string
	var generation, takenAt int64
	var forced bool
	err = tx.QueryRow(ctx, `
		SELECT r.id::text, r.status, r.node_id::text, d.role_generation, r.taken_at, r.forced
		FROM managed_database_replicas r JOIN managed_databases d ON d.id = r.database_id
		WHERE r.database_id = $1::uuid AND (r.node_id = $2::uuid OR d.node_id = $2::uuid AND (r.holds_primary OR r.status NOT IN ('removing', 'old_primary')))
		FOR UPDATE`, databaseID, nodeID).
		Scan(&id, &status, &replicaNode, &generation, &takenAt, &forced)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	update := func(set string, args ...any) error {
		_, err := tx.Exec(ctx, `UPDATE managed_database_replicas SET `+set+` WHERE id = $1::uuid`, append([]any{id}, args...)...)
		return err
	}
	if status == "old_primary" {
		// The report of the clean stop, before the change, also says "stopped", and its container is still there.
		if item.Status == "stopped" && item.Replication == nil {
			err = update(`stopped = TRUE`)
		}
		return true, err
	}
	onReplica := nodeID == replicaNode
	switching := status == "stopping_primary" || status == "promoting" || status == "removing" && !onReplica
	observed := item.Replication
	if observed == nil || observed.Generation != generation {
		return onReplica || switching, nil // from before the last change, or from an older agent
	}
	problem := truncate(observed.Error, 500)
	giveUp := func(reason string) error {
		if err := update(`status = 'ready', last_error = '', switch_error = $2`, truncate(reason, 500)); err != nil {
			return err
		}
		return changeRoles(ctx, tx, databaseID)
	}
	switch {
	case status == "removing" && !onReplica: // the primary waits, stopped
	case onReplica && observed.State == "removed" && status == "removing":
		if problem != "" { // it was a primary, so its data stays, and somebody has to know where
			err = update(`status = 'old_primary', stopped = TRUE, holds_primary = FALSE, last_error = $2`, problem)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM managed_database_replicas WHERE id = $1::uuid`, id)
		}
		if err == nil {
			err = changeRoles(ctx, tx, databaseID)
		}
	case onReplica && observed.State == "promoted" && status == "promoting":
		err = swapPrimary(ctx, tx, tenantID, databaseID, id)
	case onReplica && observed.State == "incomplete" && status == "promoting":
		err = giveUp("the replica did not receive all the data, so the main database started again. " + problem)
	case onReplica && status == "creating" && observed.State == "following" && observed.Connected:
		err = update(`status = 'ready', last_error = ''`)
	case onReplica && status != "failed":
		err = update(`last_error = $2`, problem)
	case onReplica || status == "promoting":
	case status == "stopping_primary":
		if observed.State != "primary_stopped" {
			break
		}
		if problem != "" && !forced {
			err = giveUp("the main database did not stop well, so it started again. " + problem)
			break
		}
		required := observed.LSN
		if forced {
			required = 0
		}
		if err = update(`status = 'promoting', required_lsn = $2`, required); err == nil {
			err = changeRoles(ctx, tx, databaseID)
		}
	case observed.State == "failed":
		err = update(`connected = FALSE, last_error = $2`, problem)
	case observed.State == "primary":
		if observed.TakenAt == takenAt {
			err = update(`reported_at = NOW()`)
			break
		}
		err = update(`
			safe_until = CASE WHEN status = 'creating' THEN NULL -- its first copy also counts as a connection
			                  WHEN $4::boolean AND $3::bigint >= $2::bigint THEN COALESCE(reported_at, safe_until)
			                  WHEN $4::boolean AND primary_lsn > 0 AND $3::bigint >= primary_lsn THEN COALESCE(primary_lsn_at, safe_until) ELSE safe_until END,
			alerted_at = CASE WHEN $4::boolean AND $3::bigint >= primary_lsn THEN NULL ELSE alerted_at END,
			primary_lsn = $2::bigint, primary_lsn_at = reported_at, reported_at = NOW(), taken_at = $5, connected = $4::boolean,
			behind_bytes = CASE WHEN $3::bigint > 0 THEN GREATEST($2::bigint - $3::bigint, 0) ELSE behind_bytes + GREATEST($2::bigint - primary_lsn, 0) END,
			status = CASE WHEN $6::boolean THEN 'failed' ELSE status END,
			last_error = CASE WHEN $6::boolean THEN 'the replica was away for too long, and the main database already deleted what it needs. Remove it and add it again' ELSE last_error END`,
			observed.LSN, observed.ConfirmedLSN, observed.Connected, observed.TakenAt, observed.TooLate)
	}
	return onReplica || switching, err
}

// swapPrimary makes the replica the main database, and leaves its old node with the order to stop.
func swapPrimary(ctx context.Context, tx pgx.Tx, tenantID, databaseID, replicaID string) error {
	var oldNode, volume, newNode, name string
	var safeUntil *time.Time
	var forced bool
	if err := tx.QueryRow(ctx, `
		SELECT d.node_id::text, COALESCE(NULLIF(d.volume_name, ''), $3), r.node_id::text, d.name, r.safe_until, r.forced
		FROM managed_databases d JOIN managed_database_replicas r ON r.database_id = d.id WHERE d.id = $1::uuid AND r.id = $2::uuid`,
		databaseID, replicaID, ManagedDBVolumeName(databaseID)).Scan(&oldNode, &volume, &newNode, &name, &safeUntil, &forced); err != nil {
		return err
	}
	for _, query := range []string{
		`UPDATE managed_database_operations SET status = 'failed', error = 'the database moved to another server', finished_at = NOW()
		 WHERE database_id = $1::uuid AND status IN ('pending', 'running') AND $2 <> ''`,
		`UPDATE managed_databases d SET node_id = r.node_id, volume_name = r.volume_name, volume_path = 'docker:' || r.volume_name,
		        status = 'provisioning', container_id = '', last_error = '', role_generation = role_generation + 1, updated_at = NOW()
		 FROM managed_database_replicas r WHERE d.id = $1::uuid AND r.id = $2::uuid`,
	} {
		if _, err := tx.Exec(ctx, query, databaseID, replicaID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE managed_database_replicas SET status = 'old_primary', node_id = $2::uuid, volume_name = $3, port = 0, secret_ciphertext = NULL,
		       secret_nonce = NULL, connected = FALSE, last_error = '', apps_pending = TRUE, created_at = NOW()
		WHERE id = $1::uuid`, replicaID, oldNode, volume); err != nil {
		return err
	}
	metadata := map[string]string{"name": name, "from_node": oldNode, "to_node": newNode, "primary_is_lost": fmt.Sprint(forced)}
	if forced && safeUntil != nil {
		metadata["safe_until"] = safeUntil.UTC().Format(time.RFC3339)
	}
	return writeAudit(ctx, tx, tenantID, "database.replica_promoted", "managed_database", databaseID, AuditActor{}, metadata)
}

// FollowPromotedDatabases deploys the apps that use a database on its new node, when it is ready. The
// address does not change: only the node.
func FollowPromotedDatabases(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	type move struct{ replicaID, databaseID, nodeID, project, environment string }
	var moves []move
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT r.id::text, d.id::text, d.node_id::text, d.project_id::text, d.environment_id::text
			FROM managed_database_replicas r JOIN managed_databases d ON d.id = r.database_id WHERE r.apps_pending AND d.status = 'ready'`)
		if err != nil {
			return err
		}
		moves, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (m move, err error) {
			return m, row.Scan(&m.replicaID, &m.databaseID, &m.nodeID, &m.project, &m.environment)
		})
		return err
	}); err != nil {
		return err
	}
	for _, m := range moves {
		apps, err := appsWithDatabase(ctx, pool, tenantID, m.project, m.environment, m.databaseID)
		if err != nil {
			return err
		}
		var problems []string
		for _, app := range apps {
			if app.fixed {
				problems = append(problems, app.name+" has volumes or is of a Compose file, so it cannot move alone")
				continue
			}
			if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE workloads SET preferred_node_id = $2::uuid, updated_at = NOW() WHERE id = $1::uuid`, app.id, m.nodeID)
				return err
			}); err != nil {
				return err
			}
			if app.running {
				if _, _, err := DeployWorkloadReplicas(ctx, pool, tenantID, app.id, app.port, AuditActor{}); err != nil {
					problems = append(problems, app.name+": "+err.Error())
				}
			}
		}
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE managed_database_replicas SET apps_pending = FALSE, last_error = $2 WHERE id = $1::uuid`,
				m.replicaID, truncate(strings.Join(problems, "; "), 500))
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

type appOfDatabase struct {
	id, name, environmentID string
	port                    int32
	fixed, running          bool
}

// ManagedDatabaseApp is an app that uses a database. Stays: it cannot follow it to another node.
type ManagedDatabaseApp struct {
	ID, Name string
	Stays    bool
}

func ListManagedDatabaseApps(ctx context.Context, pool *pgxpool.Pool, tenantID string, database ManagedDatabase) ([]ManagedDatabaseApp, error) {
	found, err := appsWithDatabase(ctx, pool, tenantID, database.ProjectID, database.EnvironmentID, database.ID)
	if err != nil {
		return nil, err
	}
	apps := make([]ManagedDatabaseApp, len(found))
	for i, app := range found {
		apps[i] = ManagedDatabaseApp{ID: app.id, Name: app.name, Stays: app.fixed}
	}
	return apps, nil
}

// appsWithDatabase looks for the address of the database in the variables of the apps, also the shared ones.
func appsWithDatabase(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, environmentID, databaseID string) (out []appOfDatabase, err error) {
	host := ManagedDBContainerName(databaseID)
	return out, withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return eachAppVariables(ctx, tx, tenantID, projectID, environmentID, func(app appOfDatabase, variables map[string]string) {
			for _, value := range variables {
				if strings.Contains(value, host) {
					out = append(out, app)
					return
				}
			}
		})
	})
}

// eachAppVariables calls see with each app of a project and the variables that it gets, also the shared ones. An empty
// environmentID is for all of them.
func eachAppVariables(ctx context.Context, tx pgx.Tx, tenantID, projectID, environmentID string, see func(appOfDatabase, map[string]string)) error {
	rows, err := tx.Query(ctx, `
		SELECT w.id::text, w.name, w.container_port, w.env_vars::text, COALESCE(p.team_id::text, ''),
		       jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) > 0 OR COALESCE(w.compose_service, '') <> '',
		       w.status NOT IN ('stopped', 'pending', 'building'), COALESCE(w.environment_id::text, '')
		FROM workloads w JOIN projects p ON p.id = w.project_id
		WHERE w.project_id = $1::uuid AND ($2 = '' OR w.environment_id::text = $2) AND w.status <> 'deleting' ORDER BY w.created_at`, projectID, environmentID)
	if err != nil {
		return err
	}
	type found struct {
		app       appOfDatabase
		env, team string
	}
	apps, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f found, err error) {
		return f, row.Scan(&f.app.id, &f.app.name, &f.app.port, &f.env, &f.team, &f.app.fixed, &f.app.running, &f.app.environmentID)
	})
	if err != nil {
		return err
	}
	for _, f := range apps {
		own, err := decodeEnvironmentJSON(f.env)
		if err != nil {
			return err
		}
		all, err := ResolveWorkloadEnv(ctx, tx, ResolveWorkloadEnvInput{
			OrganizationID: tenantID, TeamID: f.team, ProjectID: projectID, EnvironmentID: f.app.environmentID, WorkloadID: f.app.id, WorkloadEnv: own,
		})
		if err != nil {
			all = own // its own problem, which its page already says
		}
		see(f.app, all)
	}
	return nil
}

// AlertLateReplicas tells people once when a replica stops receiving data.
func AlertLateReplicas(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			UPDATE managed_database_replicas r SET alerted_at = NOW()
			FROM managed_databases d, projects p, nodes n
			WHERE d.id = r.database_id AND p.id = d.project_id AND n.id = r.node_id AND r.alerted_at IS NULL
			  AND r.status IN ('creating', 'ready', 'failed') AND (r.status = 'failed' OR COALESCE(r.safe_until, CASE WHEN r.last_error <> '' THEN r.created_at END) < NOW() - make_interval(secs => $1))
			RETURNING r.id::text, d.id::text, d.project_id::text, p.name, d.name, n.name, r.safe_until, r.last_error, EXTRACT(EPOCH FROM r.alerted_at)::bigint`, replicaLate.Seconds())
		if err != nil {
			return err
		}
		type late struct {
			id, database, project, projectName, name, node, problem string
			safeUntil                                               *time.Time
			at                                                      int64
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l late, err error) {
			return l, row.Scan(&l.id, &l.database, &l.project, &l.projectName, &l.name, &l.node, &l.safeUntil, &l.problem, &l.at)
		})
		if err != nil {
			return err
		}
		for _, l := range items {
			message := fmt.Sprintf("the replica of %q on %s has no data yet. %s", l.name, l.node, l.problem)
			if l.safeUntil != nil {
				message = fmt.Sprintf("the replica of %q on %s has no new data since %s UTC. %s", l.name, l.node, l.safeUntil.UTC().Format("2006-01-02 15:04:05"), l.problem)
			}
			message = strings.TrimSpace(message)
			if _, err := tx.Exec(ctx, `INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
				VALUES ($1::uuid, 'replica.late', 'warning', $2, 'managed_database', $3)`, tenantID, message, l.database); err != nil {
				return err
			}
			if err := EnqueueNotification(ctx, tx, tenantID, l.project, "replica.late", fmt.Sprintf("replica.late:%s:%d", l.id, l.at), map[string]string{
				"event": "replica.late", "project_name": l.projectName, "message": message,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
