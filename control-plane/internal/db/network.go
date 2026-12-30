package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/network"
	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type NetworkPeer struct {
	NodeID     string
	NodeName   string
	PublicKey  string
	Address    string
	Endpoint   string
	AllowedIPs string
}

type NetworkDNSRecord struct {
	Name  string
	Type  string
	Value string
	TTL   int32
}

type NetworkCertificate struct {
	Hostname string
	CertPEM  string
	KeyPEM   string
	NotAfter time.Time
	Issuer   string
}

type DesiredNetworkPlan struct {
	Generation   int64
	Interface    string
	Address      string
	ListenPort   int32
	PrivateKey   string
	PublicKey    string
	Peers        []NetworkPeer
	DNSRecords   []NetworkDNSRecord
	Nftables     string
	WGConfig     string
	Certificates []NetworkCertificate
	Apply        bool
	EgressLimits []EgressLimit
}

// EgressLimit is an app that only reaches Allowed outside of its project (#645).
type EgressLimit struct {
	WorkloadID  string
	NetworkName string
	ProjectID   string
	Allowed     []string
}

type ObservedNetwork struct {
	Generation int64
	Status     string
	Message    string
	LogLines   []string
	// active | failed. Empty: the agent is too old to limit apps (#645).
	EgressStatus  string
	EgressMessage string
}

type EgressPolicy struct {
	ID             string
	OrganizationID string
	WorkloadID     string
	Mode           string
	Allowlist      []string
	// off | not_running | applying | active | failed | old_agent.
	State   string
	Message string
}

type NetworkStatus struct {
	NodesReady   int
	NodesTotal   int
	DNSRecords   int
	Certificates int
	OverlayCIDR  string
	DNSSuffix    string
	ApplyEnabled bool
	Nodes        []NodeNetworkView
}

type NodeNetworkView struct {
	NodeID        string
	Name          string
	Role          string
	Status        string
	WGAddress     string
	WGPublicKey   string
	NetworkStatus string
	LastError     string
	Generation    int64
	ObservedGen   int64
}

// NetworkApplyEnabled gates WireGuard/nft apply on the local runtime and sets DesiredNetworkPlan.apply
// in agent heartbeats (#48). Default is **on** (live apply when the agent has wg-quick + nft).
// Opt out with NORIX_APPLY_WIREGUARD=0|false|off|no|dry-run (configs still written; no wg-quick/nft).
// Agents skip live apply when tools/capabilities are missing even if this returns true.
// GetNetworkStatusResponse.apply_enabled mirrors this flag for the dashboard.
func NetworkApplyEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("NORIX_APPLY_WIREGUARD")))
	switch value {
	case "0", "false", "no", "off", "dry-run", "dryrun":
		return false
	default:
		// empty, 1, true, yes, on, or unknown → apply enabled
		return true
	}
}

func EnsureNodeNetworkIdentity(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	// Older versions could give the address of a node to a second one: the newest gets another.
	var ready bool
	err = tx.QueryRow(ctx, `
		SELECT n.wg_public_key <> '' AND n.wg_address <> '' AND NOT EXISTS (
			SELECT 1 FROM nodes older
			WHERE older.wg_address = n.wg_address AND (older.created_at, older.id) < (n.created_at, n.id))
		FROM nodes n WHERE n.id = $1::uuid`, nodeID).Scan(&ready)
	if err != nil {
		return err
	}
	if ready {
		return tx.Commit(ctx)
	}
	pair, err := network.GenerateKeyPair()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('norix.wg_address:' || $1, 0))`, tenantID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT wg_address FROM nodes WHERE wg_address <> ''`)
	if err != nil {
		return err
	}
	used, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	index := uint32(1)
	for slices.Contains(used, network.NodeAddress(index)) {
		index++
	}
	address := network.NodeAddress(index)
	key, keyErr := secrets.KeyFromEnv()
	var enc, nonce []byte
	if keyErr == nil {
		enc, nonce, err = secrets.Encrypt(key, []byte(pair.PrivateKey))
		if err != nil {
			return err
		}
	} else {
		// Dev fallback: store plaintext bytes when secrets key is unset.
		enc = []byte(pair.PrivateKey)
		nonce = []byte(secrets.DevNonceMarker)
	}
	_, err = tx.Exec(ctx, `
		UPDATE nodes SET
			wg_public_key = $2,
			wg_private_key_enc = $3,
			wg_private_key_nonce = $4,
			wg_address = $5,
			wg_listen_port = $6,
			network_status = CASE WHEN network_status = '' THEN 'pending' ELSE network_status END,
			updated_at = NOW()
		WHERE id = $1::uuid`, nodeID, pair.PublicKey, enc, nonce, address, network.DefaultWGPort)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// WireGuardRotation is the result of RotateNodeWireGuardKeys (#48).
type WireGuardRotation struct {
	Node        Node
	WGPublicKey string
	WGAddress   string
}

// RotateNodeWireGuardKeys replaces the node's WireGuard keypair, keeps the overlay address,
// and bumps network_generation on every node in the org so peers rebuild AllowedIPs/endpoints (#48).
func RotateNodeWireGuardKeys(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, actor AuditActor) (WireGuardRotation, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return WireGuardRotation{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return WireGuardRotation{}, err
	}
	pair, err := network.GenerateKeyPair()
	if err != nil {
		return WireGuardRotation{}, err
	}
	key, keyErr := secrets.KeyFromEnv()
	var enc, nonce []byte
	if keyErr == nil {
		enc, nonce, err = secrets.Encrypt(key, []byte(pair.PrivateKey))
		if err != nil {
			return WireGuardRotation{}, err
		}
	} else {
		enc = []byte(pair.PrivateKey)
		nonce = []byte(secrets.DevNonceMarker)
	}
	gen := time.Now().Unix()
	var wgAddress string
	err = tx.QueryRow(ctx, `
		UPDATE nodes SET
			wg_public_key = $2,
			wg_private_key_enc = $3,
			wg_private_key_nonce = $4,
			network_generation = $5,
			network_status = 'pending',
			updated_at = NOW()
		WHERE id = $1::uuid AND organization_id = $6::uuid
		RETURNING COALESCE(wg_address, '')`,
		nodeID, pair.PublicKey, enc, nonce, gen, tenantID).Scan(&wgAddress)
	if err == pgx.ErrNoRows {
		return WireGuardRotation{}, fmt.Errorf("node not found")
	}
	if err != nil {
		return WireGuardRotation{}, fmt.Errorf("rotate wg keys: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE nodes SET network_generation = $2, updated_at = NOW()
		WHERE organization_id = $1::uuid AND id <> $3::uuid`,
		tenantID, gen, nodeID)
	if err != nil {
		return WireGuardRotation{}, fmt.Errorf("bump peer generations: %w", err)
	}
	if err := writeAudit(ctx, tx, tenantID, "node.wg_rotate", "node", nodeID, actor, map[string]string{
		"wg_public_key": pair.PublicKey,
	}); err != nil {
		return WireGuardRotation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return WireGuardRotation{}, err
	}
	node, err := GetNode(ctx, pool, tenantID, nodeID)
	if err != nil {
		return WireGuardRotation{}, err
	}
	return WireGuardRotation{Node: node, WGPublicKey: pair.PublicKey, WGAddress: wgAddress}, nil
}

func EnsureOrgNetwork(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM projects ORDER BY created_at`)
	if err != nil {
		return err
	}
	projects, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	marks := make([]int32, len(projects))
	for i := range projects {
		marks[i] = int32(network.ProjectMark(i + 1))
	}
	// Every node asks for this all the time. A row that is right is not written: a write locks it, and
	// the nodes wait for each other (#679).
	if _, err := tx.Exec(ctx, `
		INSERT INTO project_network (organization_id, project_id, isolation_mark, subnet_cidr)
		SELECT $1::uuid, v.project_id, v.mark, $4 FROM unnest($2::uuid[], $3::int[]) AS v (project_id, mark)
		WHERE NOT EXISTS (SELECT 1 FROM project_network n WHERE n.project_id = v.project_id AND n.isolation_mark = v.mark)
		ORDER BY v.project_id
		ON CONFLICT (project_id) DO UPDATE SET isolation_mark = EXCLUDED.isolation_mark, updated_at = NOW()`,
		tenantID, projects, marks, network.OverlayCIDR); err != nil {
		return err
	}
	if err := ensurePlatformCertTx(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := syncWorkloadDNSTx(ctx, tx, tenantID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ensurePlatformCertTx(ctx context.Context, tx pgx.Tx, tenantID string) error {
	var count int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM platform_certificates
		WHERE hostname = $1 AND not_after > NOW() + INTERVAL '7 days'`, network.WildcardHostname()).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	bundle, err := network.IssuePlatformCertificate(network.WildcardHostname(), 0)
	if err != nil {
		return err
	}
	key, keyErr := secrets.KeyFromEnv()
	var enc, nonce []byte
	if keyErr == nil {
		enc, nonce, err = secrets.Encrypt(key, []byte(bundle.KeyPEM))
		if err != nil {
			return err
		}
	} else {
		enc = []byte(bundle.KeyPEM)
		nonce = []byte(secrets.DevNonceMarker)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO platform_certificates (organization_id, hostname, cert_pem, key_pem_enc, key_nonce, not_before, not_after, issuer)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (organization_id, hostname) DO UPDATE SET
			cert_pem = EXCLUDED.cert_pem,
			key_pem_enc = EXCLUDED.key_pem_enc,
			key_nonce = EXCLUDED.key_nonce,
			not_before = EXCLUDED.not_before,
			not_after = EXCLUDED.not_after,
			issuer = EXCLUDED.issuer,
			updated_at = NOW()`,
		tenantID, bundle.Hostname, bundle.CertPEM, enc, nonce, bundle.NotBefore, bundle.NotAfter, bundle.Issuer)
	return err
}

func syncWorkloadDNSTx(ctx context.Context, tx pgx.Tx, tenantID string) error {
	rows, err := tx.Query(ctx, `
		SELECT w.id::text, w.project_id::text, w.name, p.name, COALESCE(n.wg_address, ''), COALESCE(w.host_port, 0),
		       CASE WHEN e.isolated THEN e.slug ELSE '' END
		FROM workloads w
		JOIN environments e ON e.id = w.environment_id
		JOIN projects p ON p.id = w.project_id
		LEFT JOIN nodes n ON n.id = w.assigned_node_id
		WHERE w.status <> 'deleting'
		ORDER BY w.created_at, w.id`)
	if err != nil {
		return err
	}
	type dnsRow struct {
		WorkloadID, ProjectID, WorkloadName, ProjectName, WGAddress string
		HostPort                                                    int32
		IsolatedSlug                                                string
	}
	items := make([]dnsRow, 0)
	for rows.Next() {
		var item dnsRow
		if err := rows.Scan(&item.WorkloadID, &item.ProjectID, &item.WorkloadName, &item.ProjectName, &item.WGAddress, &item.HostPort, &item.IsolatedSlug); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Two projects can give the same name: the first application keeps it.
	taken := map[string]bool{}
	var names, values, projects, workloads []string
	for _, item := range items {
		fqdn := network.ServiceFQDN(item.ProjectName, item.WorkloadName)
		if item.IsolatedSlug != "" {
			fqdn = network.EnvironmentFQDN(item.ProjectName, item.IsolatedSlug, item.WorkloadName)
		}
		value := strings.TrimSuffix(item.WGAddress, "/32")
		if value == "" {
			value = "127.0.0.1"
		}
		if taken[fqdn] {
			continue
		}
		taken[fqdn] = true
		names, values, projects, workloads = append(names, fqdn), append(values, value), append(projects, item.ProjectID), append(workloads, item.WorkloadID)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO network_dns_records (organization_id, project_id, workload_id, name, record_type, value, ttl_seconds)
		SELECT $1::uuid, v.project_id, v.workload_id, v.name, 'A', v.value, 30
		FROM unnest($2::uuid[], $3::uuid[], $4::text[], $5::text[]) AS v (project_id, workload_id, name, value)
		WHERE NOT EXISTS (SELECT 1 FROM network_dns_records r WHERE r.organization_id = $1::uuid AND r.name = v.name AND r.record_type = 'A'
			AND r.value = v.value AND r.workload_id = v.workload_id)
		ORDER BY v.name
		ON CONFLICT (organization_id, name, record_type) DO UPDATE SET
			value = EXCLUDED.value, workload_id = EXCLUDED.workload_id, updated_at = NOW()`,
		tenantID, projects, workloads, names, values)
	return err
}

func GetDesiredNetworkPlan(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (DesiredNetworkPlan, error) {
	if err := EnsureNodeNetworkIdentity(ctx, pool, tenantID, nodeID); err != nil {
		return DesiredNetworkPlan{}, err
	}
	if err := EnsureOrgNetwork(ctx, pool, tenantID); err != nil {
		return DesiredNetworkPlan{}, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return DesiredNetworkPlan{}, err
	}

	var plan DesiredNetworkPlan
	var enc, nonce []byte
	var generation int64
	err = tx.QueryRow(ctx, `
		SELECT wg_public_key, wg_private_key_enc, wg_private_key_nonce, wg_address, wg_listen_port, network_generation
		FROM nodes WHERE id = $1::uuid`, nodeID).Scan(
		&plan.PublicKey, &enc, &nonce, &plan.Address, &plan.ListenPort, &generation,
	)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}
	plan.PrivateKey = decryptNetworkSecret(enc, nonce)
	plan.Interface = "wg-norix"
	plan.Apply = NetworkApplyEnabled()
	plan.Generation = generation
	if plan.Generation <= 0 {
		plan.Generation = time.Now().Unix()
		_, _ = tx.Exec(ctx, `UPDATE nodes SET network_generation = $2 WHERE id = $1::uuid`, nodeID, plan.Generation)
	}

	rows, err := tx.Query(ctx, `
		SELECT id::text, name, wg_public_key, wg_address, wg_listen_port, address
		FROM nodes
		WHERE id <> $1::uuid AND status = 'online' AND wg_public_key <> '' AND wg_address <> ''
		ORDER BY wg_address`, nodeID)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}
	peers := make([]NetworkPeer, 0)
	wgPeers := make([]network.PeerConfig, 0)
	for rows.Next() {
		var peer NetworkPeer
		var listenPort int32
		var address string
		if err := rows.Scan(&peer.NodeID, &peer.NodeName, &peer.PublicKey, &peer.Address, &listenPort, &address); err != nil {
			rows.Close()
			return DesiredNetworkPlan{}, err
		}
		peer.AllowedIPs = peer.Address
		// Never the hostname: wg-quick stops when one name has no DNS, and then no node is connected.
		// A node without an address here connects by itself, and the others learn where it is.
		if ip, err := netip.ParseAddr(address); err == nil && !ip.IsLoopback() && listenPort > 0 {
			peer.Endpoint = netip.AddrPortFrom(ip, uint16(listenPort)).String()
		}
		peers = append(peers, peer)
		wgPeers = append(wgPeers, network.PeerConfig{
			PublicKey: peer.PublicKey, AllowedIPs: peer.AllowedIPs, Endpoint: peer.Endpoint,
			NodeID: peer.NodeID, NodeName: peer.NodeName, Address: peer.Address,
		})
	}
	rows.Close()
	plan.Peers = peers
	plan.WGConfig = network.RenderWGQuick(plan.Interface, plan.PrivateKey, plan.Address, int(plan.ListenPort), wgPeers)

	dnsRows, err := tx.Query(ctx, `
		SELECT name, record_type, value, ttl_seconds FROM network_dns_records ORDER BY name`)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}
	for dnsRows.Next() {
		var item NetworkDNSRecord
		if err := dnsRows.Scan(&item.Name, &item.Type, &item.Value, &item.TTL); err != nil {
			dnsRows.Close()
			return DesiredNetworkPlan{}, err
		}
		plan.DNSRecords = append(plan.DNSRecords, item)
	}
	dnsRows.Close()

	plan.Nftables = network.CleanupNftables
	plan.EgressLimits, err = egressLimitsForNode(ctx, tx, nodeID)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}

	certRows, err := tx.Query(ctx, `
		SELECT hostname, cert_pem, key_pem_enc, key_nonce, not_after, issuer
		FROM platform_certificates WHERE not_after > NOW()`)
	if err != nil {
		return DesiredNetworkPlan{}, err
	}
	for certRows.Next() {
		var item NetworkCertificate
		var keyEnc, keyNonce []byte
		if err := certRows.Scan(&item.Hostname, &item.CertPEM, &keyEnc, &keyNonce, &item.NotAfter, &item.Issuer); err != nil {
			certRows.Close()
			return DesiredNetworkPlan{}, err
		}
		item.KeyPEM = decryptNetworkSecret(keyEnc, keyNonce)
		plan.Certificates = append(plan.Certificates, item)
	}
	certRows.Close()

	if err := tx.Commit(ctx); err != nil {
		return DesiredNetworkPlan{}, err
	}
	return plan, nil
}

func decryptNetworkSecret(enc, nonce []byte) string {
	if len(enc) == 0 {
		return ""
	}
	// Legacy local/dev rows stored plaintext with a fixed nonce marker
	// (same convention as TOTP). Do not pass that nonce to AES-GCM.
	if secrets.IsDevNonce(nonce) {
		return string(enc)
	}
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return string(enc)
	}
	plain, err := secrets.Decrypt(key, enc, nonce)
	if err != nil {
		// Wrong key / corrupt blob: empty string, never treat ciphertext as a key.
		return ""
	}
	return string(plain)
}

func ApplyObservedNetwork(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, observed ObservedNetwork) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	status := strings.TrimSpace(observed.Status)
	if status == "" {
		status = "ready"
	}
	_, err = tx.Exec(ctx, `
		UPDATE nodes SET
			network_status = $2,
			network_last_error = COALESCE($3, ''),
			network_observed_generation = $4,
			egress_status = $5,
			egress_error = $6,
			updated_at = NOW()
		WHERE id = $1::uuid`, nodeID, status, observed.Message, observed.Generation, observed.EgressStatus, observed.EgressMessage)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func UpsertEgressPolicy(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, mode string, allowlist []string, actor AuditActor) (EgressPolicy, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "allow"
	}
	if mode != "allow" && mode != "deny" && mode != "allowlist" {
		return EgressPolicy{}, fmt.Errorf("mode must be allow, deny, or allowlist")
	}
	if mode != "allowlist" {
		allowlist = nil
	}
	allowlist, err := network.ParseAllowedAddresses(allowlist)
	if err != nil {
		return EgressPolicy{}, err
	}
	if mode == "allowlist" && len(allowlist) == 0 {
		return EgressPolicy{}, errors.New("write at least one IP address")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return EgressPolicy{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return EgressPolicy{}, err
	}
	// The foreign key does not see the organization: check that the app is of this one.
	var runtime string
	err = tx.QueryRow(ctx, `SELECT runtime FROM workloads WHERE id::text = $1`, workloadID).Scan(&runtime)
	if errors.Is(err, pgx.ErrNoRows) {
		return EgressPolicy{}, errors.New("the app does not exist")
	}
	if err != nil {
		return EgressPolicy{}, err
	}
	// Micro-VMs and functions are not in a Docker network, so the rules do not see them.
	if mode != "allow" && (runtime == "microvm" || runtime == "wasm") {
		return EgressPolicy{}, errors.New("only an app in a container can be limited")
	}
	raw, _ := json.Marshal(allowlist)
	var policy EgressPolicy
	var allowText string
	err = tx.QueryRow(ctx, `
		INSERT INTO workload_egress_policies (organization_id, workload_id, mode, allowlist)
		VALUES ($1::uuid, $2::uuid, $3, $4::jsonb)
		ON CONFLICT (workload_id) DO UPDATE SET mode = EXCLUDED.mode, allowlist = EXCLUDED.allowlist, updated_at = NOW()
		RETURNING id::text, organization_id::text, workload_id::text, mode, allowlist::text`,
		tenantID, workloadID, mode, raw,
	).Scan(&policy.ID, &policy.OrganizationID, &policy.WorkloadID, &policy.Mode, &allowText)
	if err != nil {
		return EgressPolicy{}, err
	}
	_ = json.Unmarshal([]byte(allowText), &policy.Allowlist)
	_ = writeAudit(ctx, tx, tenantID, "network.egress_updated", "workload", workloadID, actor, map[string]string{"mode": mode})
	// Without a new generation the nodes do not see the change.
	if _, err := tx.Exec(ctx, `UPDATE nodes SET network_generation = network_generation + 1, updated_at = NOW()`); err != nil {
		return EgressPolicy{}, err
	}
	return policy, tx.Commit(ctx)
}

// egressLimitsForNode lists every limited app: during a drain the old copy is still on a node that
// it is no longer assigned to. Only the nodes where the app starts get the name of its network.
func egressLimitsForNode(ctx context.Context, tx pgx.Tx, nodeID string) ([]EgressLimit, error) {
	rows, err := tx.Query(ctx, `
		SELECT w.id::text,
		       CASE WHEN here.found THEN w.project_id::text ELSE '' END,
		       CASE WHEN here.found THEN `+workloadNetworkSQL+` ELSE '' END,
		       CASE WHEN e.mode = 'allowlist' THEN e.allowlist ELSE '[]'::jsonb END::text
		FROM workload_egress_policies e
		JOIN workloads w ON w.id = e.workload_id
		CROSS JOIN LATERAL (
		  SELECT EXISTS (SELECT 1 FROM workload_replicas wr
		                 WHERE wr.workload_id = w.id AND wr.assigned_node_id = $1::uuid)
		      -- A job that uses the image of the app has its limits (#482).
		      OR EXISTS (SELECT 1 FROM job_runs r JOIN scheduled_jobs j ON j.id = r.job_id
		                 WHERE j.workload_id = w.id AND r.node_id = $1::uuid AND r.status IN ('pending', 'running')) AS found
		) here
		WHERE e.mode <> 'allow'
		ORDER BY w.id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []EgressLimit
	for rows.Next() {
		var item EgressLimit
		var allowed string
		if err := rows.Scan(&item.WorkloadID, &item.ProjectID, &item.NetworkName, &allowed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(allowed), &item.Allowed); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func ListEgressPolicies(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]EgressPolicy, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT e.id::text, e.organization_id::text, e.workload_id::text, e.mode, e.allowlist::text,
		       CASE
		         WHEN e.mode = 'allow' THEN 'off'
		         WHEN node.total = 0 THEN 'not_running'
		         WHEN node.failed > 0 THEN 'failed'
		         WHEN node.behind > 0 THEN 'applying'
		         WHEN node.old > 0 THEN 'old_agent'
		         ELSE 'active'
		       END,
		       CASE WHEN e.mode = 'allow' THEN '' ELSE node.message END
		FROM workload_egress_policies e
		CROSS JOIN LATERAL (
		  SELECT COUNT(*) AS total,
		         COUNT(*) FILTER (WHERE n.egress_status = 'failed') AS failed,
		         COUNT(*) FILTER (WHERE n.network_observed_generation < n.network_generation) AS behind,
		         COUNT(*) FILTER (WHERE n.egress_status = '') AS old,
		         COALESCE(MAX(n.name || ': ' || n.egress_error) FILTER (WHERE n.egress_status = 'failed'), '') AS message
		  FROM nodes n
		  WHERE EXISTS (SELECT 1 FROM workload_replicas wr
		                WHERE wr.workload_id = e.workload_id AND wr.assigned_node_id = n.id)
		) node
		ORDER BY e.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]EgressPolicy, 0)
	for rows.Next() {
		var item EgressPolicy
		var allowText string
		if err := rows.Scan(&item.ID, &item.OrganizationID, &item.WorkloadID, &item.Mode, &allowText, &item.State, &item.Message); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(allowText), &item.Allowlist)
		result = append(result, item)
	}
	return result, rows.Err()
}

func ListDNSRecords(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]NetworkDNSRecord, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT name, record_type, value, ttl_seconds FROM network_dns_records ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]NetworkDNSRecord, 0)
	for rows.Next() {
		var item NetworkDNSRecord
		if err := rows.Scan(&item.Name, &item.Type, &item.Value, &item.TTL); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func GetNetworkStatus(ctx context.Context, pool *pgxpool.Pool, tenantID string) (NetworkStatus, error) {
	_ = EnsureOrgNetwork(ctx, pool, tenantID)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return NetworkStatus{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return NetworkStatus{}, err
	}
	status := NetworkStatus{
		OverlayCIDR:  network.OverlayCIDR,
		DNSSuffix:    network.DNSSuffix,
		ApplyEnabled: NetworkApplyEnabled(),
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, name, role, status, wg_address, wg_public_key, network_status, network_last_error,
		       network_generation, network_observed_generation
		FROM nodes ORDER BY is_local DESC, name`)
	if err != nil {
		return NetworkStatus{}, err
	}
	for rows.Next() {
		var item NodeNetworkView
		if err := rows.Scan(
			&item.NodeID, &item.Name, &item.Role, &item.Status, &item.WGAddress, &item.WGPublicKey,
			&item.NetworkStatus, &item.LastError, &item.Generation, &item.ObservedGen,
		); err != nil {
			rows.Close()
			return NetworkStatus{}, err
		}
		status.NodesTotal++
		if item.NetworkStatus == "ready" {
			status.NodesReady++
		}
		status.Nodes = append(status.Nodes, item)
	}
	rows.Close()
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM network_dns_records`).Scan(&status.DNSRecords)
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM platform_certificates WHERE not_after > NOW()`).Scan(&status.Certificates)
	_ = tx.Commit(ctx)
	return status, nil
}

func BumpNetworkGeneration(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE nodes SET network_generation = network_generation + 1, updated_at = NOW()`)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
