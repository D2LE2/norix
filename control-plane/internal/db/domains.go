package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DomainRoute struct {
	ID             string
	OrganizationID string
	WorkloadID     string
	Hostname       string
	Status         string
	TLSMode        string
	EdgeGeneration int64
	LastError      string
	Proof          *DomainProof // nil: it does not wait for a code
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type DesiredEdgeRoute struct {
	DomainID       string
	Hostname       string
	Upstream       string
	Upstreams      []string // every ready replica on the node; Upstream is the first one
	TLSMode        string
	EdgeGeneration int64
	Action         string
}

type DesiredEdgePlan struct {
	Generation    int64
	Routes        []DesiredEdgeRoute
	ACMECA        string
	CaddyAdminURL string
}

type ObservedEdge struct {
	NodeID        string
	Generation    int64
	Status        string
	Message       string
	LogLines      []string
	RouteStatuses map[string]string
}

func ACMECA() string {
	if value := strings.TrimSpace(os.Getenv("NORIX_ACME_CA")); value != "" {
		return value
	}
	return ""
}

func CaddyAdminURL() string {
	if value := strings.TrimSpace(os.Getenv("NORIX_CADDY_ADMIN_URL")); value != "" {
		return strings.TrimRight(value, "/")
	}
	return "http://127.0.0.1:2019"
}

func EdgeUpstreamHost() string {
	if value := strings.TrimSpace(os.Getenv("NORIX_EDGE_UPSTREAM_HOST")); value != "" {
		return value
	}
	return "127.0.0.1"
}

func DomainPublicURL(hostname string) string {
	hostname = NormalizeHostname(hostname)
	if hostname == "" {
		return ""
	}
	port := EdgeHTTPSPort()
	if port == "443" {
		return "https://" + hostname
	}
	return fmt.Sprintf("https://%s:%s", hostname, port)
}

// EdgeHTTPSPort is where the proxy of each node receives the visits.
func EdgeHTTPSPort() string {
	if port := strings.TrimSpace(os.Getenv("NORIX_EDGE_HTTPS_PORT")); port != "" {
		return port
	}
	return "443"
}

// ErrInvalidHostname: the proxy would never receive a visit for this name.
var ErrInvalidHostname = errors.New("hostname is not valid")

// DomainProblem is why an app cannot have a name, for the person who asked for it.
type DomainProblem string

func (p DomainProblem) Error() string { return string(p) }

var validHostname = regexp.MustCompile(`^(\*\.)?[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9])?)*$`)

func NormalizeHostname(hostname string) string {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	hostname = strings.TrimPrefix(hostname, "https://")
	hostname = strings.TrimPrefix(hostname, "http://")
	hostname = strings.TrimSuffix(hostname, "/")
	return hostname
}

func ChooseTLSMode(hostname, requested string) string {
	requested = strings.ToLower(strings.TrimSpace(requested))
	if requested == "internal" || requested == "acme" {
		return requested
	}
	if IsLocalName(hostname) || os.Getenv("NORIX_FORCE_ACME") == "0" {
		return "internal"
	}
	// A browser rejects the internal certificate, so a public name gets a public one (#518).
	return "acme"
}

// IsLocalName reports names that no public authority can certify.
func IsLocalName(hostname string) bool {
	if net.ParseIP(hostname) != nil || !strings.Contains(hostname, ".") {
		return true
	}
	switch hostname[strings.LastIndex(hostname, ".")+1:] {
	case "localhost", "local", "internal", "test", "example", "invalid", "lan", "home", "arpa":
		return true
	}
	return false
}

func AssignDomain(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, hostname, tlsMode string, actor AuditActor) (DomainRoute, error) {
	hostname = NormalizeHostname(hostname)
	if hostname == "" || workloadID == "" {
		return DomainRoute{}, fmt.Errorf("workload id and hostname are required")
	}
	if len(hostname) > 253 || !validHostname.MatchString(hostname) {
		return DomainRoute{}, ErrInvalidHostname
	}
	tlsMode = ChooseTLSMode(hostname, tlsMode)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return DomainRoute{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return DomainRoute{}, err
	}

	if err := lockLiveWorkload(ctx, tx, workloadID); err != nil {
		return DomainRoute{}, err
	}

	if err := checkAppDomain(ctx, tx, tenantID, workloadID, hostname); err != nil {
		return DomainRoute{}, err
	}

	waits, err := needsProof(ctx, tx, tenantID, hostname)
	if err != nil {
		return DomainRoute{}, fmt.Errorf("look for the code of a domain: %w", err)
	}

	generation, err := nextEdgeGeneration(ctx, tx, tenantID, "domain assigned")
	if err != nil {
		return DomainRoute{}, err
	}

	var route DomainRoute
	err = tx.QueryRow(ctx, `
		INSERT INTO domain_routes (organization_id, workload_id, hostname, status, tls_mode, edge_generation, waits_proof)
		VALUES ($1::uuid, $2::uuid, $3, 'pending', $4, $5, $6)
		ON CONFLICT (organization_id, hostname)
		DO UPDATE SET
			workload_id = EXCLUDED.workload_id,
			tls_mode = EXCLUDED.tls_mode,
			-- One that opens goes on.
			waits_proof = EXCLUDED.waits_proof AND (domain_routes.waits_proof OR domain_routes.status = 'deleting'),
			status = 'pending',
			edge_generation = EXCLUDED.edge_generation,
			last_error = '',
			updated_at = NOW()
		RETURNING id::text, organization_id::text, workload_id::text, hostname, status, tls_mode, edge_generation, last_error, created_at, updated_at, waits_proof`,
		tenantID, workloadID, hostname, tlsMode, generation, waits,
	).Scan(
		&route.ID, &route.OrganizationID, &route.WorkloadID, &route.Hostname, &route.Status, &route.TLSMode,
		&route.EdgeGeneration, &route.LastError, &route.CreatedAt, &route.UpdatedAt, &waits,
	)
	if err != nil {
		return DomainRoute{}, fmt.Errorf("assign domain: %w", err)
	}
	if waits {
		record, err := readProof(ctx, tx, hostname)
		if err != nil {
			return DomainRoute{}, err
		}
		route.Proof = &record
	}

	_, _ = tx.Exec(ctx, `UPDATE workloads SET domain = $2, updated_at = NOW() WHERE id = $1::uuid`, workloadID, hostname)
	if err := writeAudit(ctx, tx, tenantID, "domain.assigned", "domain", route.ID, actor, map[string]string{
		"hostname":    hostname,
		"workload_id": workloadID,
		"tls_mode":    tlsMode,
	}); err != nil {
		return DomainRoute{}, err
	}
	return route, tx.Commit(ctx)
}

// checkAppDomain refuses a name that the panel or a port of a sandbox has: the app would hide it (#828). One that
// the app has already stays.
func checkAppDomain(ctx context.Context, tx pgx.Tx, tenantID, workloadID, hostname string) error {
	if err := lockHostnames(ctx, tx, hostname); err != nil {
		return err
	}
	var mine bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM domain_routes WHERE hostname = $1 AND workload_id = $2::uuid AND status <> 'deleting')`, hostname, workloadID).Scan(&mine); err != nil || mine {
		return err
	}
	return checkFreeName(ctx, tx, tenantID, hostname)
}

// checkFreeName needs the lock of lockHostnames.
func checkFreeName(ctx context.Context, tx pgx.Tx, tenantID, hostname string) error {
	var other bool
	var sandbox string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT s.name FROM sandbox_domains d JOIN sandboxes s ON s.id = d.sandbox_id
		                 WHERE d.freed_at IS NULL AND same_visitors(d.hostname, $1) LIMIT 1), ''),
		       domain_of_another_port($1, $2::uuid)`, hostname, tenantID).Scan(&sandbox, &other)
	switch {
	case err != nil:
		return fmt.Errorf("check domain: %w", err)
	case isPanelAddress(hostname):
		return DomainProblem(hostname + " is the address of the panel: an app cannot be there")
	case sandbox != "":
		return DomainProblem(fmt.Sprintf("%s is of the sandbox %q: close its port first", hostname, sandbox))
	case other:
		return DomainProblem(hostname + " is of a sandbox of another organization")
	}
	return nil
}

// lockHostnames makes the apps and the ports take turns until the end of the transaction. The names with the same
// parent go together, because of the wildcards.
func lockHostnames(ctx context.Context, tx pgx.Tx, names ...string) error {
	parents := []string{}
	for _, name := range names {
		_, parent, _ := strings.Cut(name, ".")
		parents = append(parents, parent)
	}
	slices.Sort(parents)
	for _, parent := range parents {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('norix.hostname:' || $1, 0))`, parent); err != nil {
			return err
		}
	}
	return nil
}

func UnassignDomain(ctx context.Context, pool *pgxpool.Pool, tenantID, domainID string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	generation, err := nextEdgeGeneration(ctx, tx, tenantID, "domain unassigned")
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE domain_routes
		SET status = 'deleting', edge_generation = $2, updated_at = NOW()
		WHERE id = $1::uuid`, domainID, generation)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("domain not found")
	}
	// The app keeps the name of another of its domains, or none.
	if _, err := tx.Exec(ctx, `
		UPDATE workloads w SET updated_at = NOW(), domain = (
			SELECT hostname FROM domain_routes WHERE workload_id = w.id AND status <> 'deleting' ORDER BY created_at DESC LIMIT 1)
		FROM domain_routes d
		WHERE d.id = $1::uuid AND w.id = d.workload_id AND w.domain = d.hostname`, domainID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, tenantID, "domain.unassigned", "domain", domainID, actor, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// waitingProofSQL joins the code that a domain of an app waits for.
const waitingProofSQL = `LEFT JOIN domain_proofs p ON d.waits_proof AND p.domain = regexp_replace(d.hostname, '^\*\.', '')`

func waitingProof(domain, code *string) *DomainProof {
	if domain == nil || code == nil {
		return nil
	}
	record := proofRecord(*domain, *code)
	return &record
}

func ListDomains(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) ([]DomainRoute, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	query := `
		SELECT d.id::text, d.organization_id::text, d.workload_id::text, d.hostname, d.status, d.tls_mode,
		       d.edge_generation, d.last_error, d.created_at, d.updated_at, p.domain, p.code
		FROM domain_routes d ` + waitingProofSQL
	args := []any{}
	if projectID != "" {
		query += ` JOIN workloads w ON w.id = d.workload_id WHERE w.project_id = $1::uuid`
		args = append(args, projectID)
	}
	query += ` ORDER BY d.hostname`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]DomainRoute, 0)
	for rows.Next() {
		var route DomainRoute
		var domain, code *string
		if err := rows.Scan(
			&route.ID, &route.OrganizationID, &route.WorkloadID, &route.Hostname, &route.Status, &route.TLSMode,
			&route.EdgeGeneration, &route.LastError, &route.CreatedAt, &route.UpdatedAt, &domain, &code,
		); err != nil {
			return nil, err
		}
		route.Proof = waitingProof(domain, code)
		result = append(result, route)
	}
	return result, rows.Err()
}

func GetDesiredEdgePlan(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string) (DesiredEdgePlan, error) {
	return getDesiredEdgePlan(ctx, pool, organizationID, nodeID, false)
}

// ForceDesiredEdgePlan rebuilds the full Caddy route set (active + pending +
// retryable failed). Used when the edge proxy lost its config (compose recreate).
func ForceDesiredEdgePlan(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string) (DesiredEdgePlan, error) {
	return getDesiredEdgePlan(ctx, pool, organizationID, nodeID, true)
}

func getDesiredEdgePlan(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string, force bool) (DesiredEdgePlan, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return DesiredEdgePlan{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return DesiredEdgePlan{}, err
	}

	var generation int64
	_ = tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(generation), 0) FROM edge_snapshots WHERE organization_id = $1::uuid`, organizationID,
	).Scan(&generation)

	rows, err := tx.Query(ctx, `
		SELECT d.id::text, d.hostname, d.tls_mode, d.edge_generation, d.status,
		       COALESCE(w.host_port, 0), COALESCE(e.node::text, ''), d.updated_at,
		       COALESCE(w.status, ''), COALESCE(wr.ready, TRUE),
		       -- The replicas on the node of the domain share its traffic (#517).
		       ARRAY(SELECT r.host_port FROM workload_replicas r
		             WHERE `+edgeReplicas+` AND r.assigned_node_id = e.node
		             ORDER BY r.replica_index)
		FROM domain_routes d
		JOIN workloads w ON w.id = d.workload_id
		CROSS JOIN LATERAL (SELECT `+edgeNode+` AS node) e
		LEFT JOIN workload_replicas wr ON wr.workload_id = w.id AND wr.replica_index = 0
		WHERE d.status = 'deleting' OR d.status IN ('pending', 'provisioning', 'active', 'failed') AND NOT d.waits_proof
		ORDER BY d.hostname`)
	if err != nil {
		return DesiredEdgePlan{}, err
	}
	defer rows.Close()

	plan := DesiredEdgePlan{
		Generation:    generation,
		Routes:        make([]DesiredEdgeRoute, 0),
		ACMECA:        ACMECA(),
		CaddyAdminURL: CaddyAdminURL(),
	}
	needsApply := force
	type pendingRow struct {
		route          DesiredEdgeRoute
		status         string
		hostPort       int32
		assignedNode   string
		updatedAt      time.Time
		workloadStatus string
		ready          bool
		readyPorts     []int32
	}
	pending := make([]pendingRow, 0)
	for rows.Next() {
		var item pendingRow
		if err := rows.Scan(&item.route.DomainID, &item.route.Hostname, &item.route.TLSMode, &item.route.EdgeGeneration, &item.status, &item.hostPort, &item.assignedNode, &item.updatedAt, &item.workloadStatus, &item.ready, &item.readyPorts); err != nil {
			return DesiredEdgePlan{}, err
		}
		if item.status == "pending" || item.status == "provisioning" || item.status == "deleting" {
			needsApply = true
		}
		// Retry failed routes after a short cooldown so a temporary dead
		// upstream (container restart) does not stick forever in the UI.
		if item.status == "failed" && item.hostPort > 0 && time.Since(item.updatedAt) >= 30*time.Second {
			needsApply = true
		}
		if item.workloadStatus == "unready" || !item.ready {
			needsApply = true
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		return DesiredEdgePlan{}, err
	}
	composeRoutes, composePending, err := ComposeEdgeRoutes(ctx, tx, nodeID)
	if err != nil {
		return DesiredEdgePlan{}, err
	}
	if composePending {
		needsApply = true
	}
	wasmRoutes, err := WasmEdgeRoutes(ctx, tx)
	if err != nil {
		return DesiredEdgePlan{}, err
	}
	if len(wasmRoutes) > 0 {
		needsApply = true
	}
	if !needsApply {
		return DesiredEdgePlan{}, tx.Commit(ctx)
	}

	for _, item := range pending {
		route := item.route
		if item.status == "deleting" {
			route.Action = "delete"
			plan.Routes = append(plan.Routes, route)
			continue
		}
		// The proxy replaces its whole configuration, so a failed route has to be in every plan:
		// without it, a change in another app would take this domain away.
		if item.hostPort <= 0 && len(item.readyPorts) == 0 {
			continue
		}
		if item.assignedNode != "" && item.assignedNode != nodeID {
			continue
		}
		// Readiness failing (#17): remove from edge instead of serving dead upstream.
		if len(item.readyPorts) == 0 && (item.workloadStatus == "unready" || !item.ready) {
			route.Action = "delete"
			plan.Routes = append(plan.Routes, route)
			continue
		}
		route.Action = "upsert"
		if len(item.readyPorts) == 0 {
			item.readyPorts = []int32{item.hostPort} // first deploy: the container is starting
		}
		for _, port := range item.readyPorts {
			route.Upstreams = append(route.Upstreams, fmt.Sprintf("http://%s:%d", EdgeUpstreamHost(), port))
		}
		route.Upstream = route.Upstreams[0]
		plan.Routes = append(plan.Routes, route)
	}
	plan.Routes = append(plan.Routes, composeRoutes...)
	plan.Routes = append(plan.Routes, wasmRoutes...)
	if composePending {
		if err := clearComposeEdgePending(ctx, tx, nodeID); err != nil {
			return DesiredEdgePlan{}, err
		}
	}
	if len(plan.Routes) == 0 {
		return DesiredEdgePlan{}, tx.Commit(ctx)
	}

	_, _ = tx.Exec(ctx, `
		UPDATE domain_routes SET status = 'provisioning', updated_at = NOW()
		WHERE status = 'pending' AND NOT waits_proof`)
	if err := tx.Commit(ctx); err != nil {
		return DesiredEdgePlan{}, err
	}
	return plan, nil
}

// The replicas that can receive the traffic of the domain of w.
const edgeReplicas = `r.workload_id = w.id AND r.ready AND r.container_id <> '' AND r.host_port > 0
	AND r.status IN ('running', 'deploying', 'failed')`

// edgeNode is the server whose proxy serves the domain of w: the one of the first replica, unless it
// has no proxy and another one with a working replica does (#593).
const edgeNode = `COALESCE((
	SELECT r.assigned_node_id FROM workload_replicas r
	JOIN nodes n ON n.id = r.assigned_node_id AND n.status = 'online' AND n.edge_state <> 'missing'
	WHERE ` + edgeReplicas + `
	ORDER BY n.edge_state = 'ready' DESC, r.assigned_node_id = w.assigned_node_id DESC, r.replica_index
	LIMIT 1), w.assigned_node_id)`

// NoProxyError starts the error of a domain whose server has no proxy. The panel explains it.
const NoProxyError = "no proxy on server "

// failNodeDomains handles a node that could not apply its plan. A domain with a working replica
// behind another proxy goes there; the others show why they do not work.
func failNodeDomains(ctx context.Context, tx pgx.Tx, observed ObservedEdge, noProxy bool) error {
	rows, err := tx.Query(ctx, `
		SELECT d.id::text FROM domain_routes d JOIN workloads w ON w.id = d.workload_id
		WHERE `+edgeNode+` = NULLIF($1, '')::uuid`, observed.NodeID)
	if err != nil {
		return err
	}
	domains, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	message := strings.TrimSpace(observed.Message)
	if message == "" {
		message = "edge apply failed"
	}
	if noProxy {
		var name string
		if err := tx.QueryRow(ctx, `UPDATE nodes SET edge_state = 'missing' WHERE id = $1::uuid RETURNING name`, observed.NodeID).Scan(&name); err != nil {
			return err
		}
		message = NoProxyError + name
		// Nobody serves these names, so there is no route to wait for.
		if _, err := tx.Exec(ctx, `DELETE FROM domain_routes WHERE id = ANY($1::uuid[]) AND status = 'deleting'`, domains); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE domain_routes d SET status = 'pending', last_error = '', updated_at = NOW()
			FROM workloads w
			WHERE w.id = d.workload_id AND d.id = ANY($1::uuid[]) AND d.status <> 'deleting'
			  AND `+edgeNode+` <> $2::uuid`, domains, observed.NodeID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE domain_routes d SET status = 'failed', last_error = $3, updated_at = NOW()
		FROM workloads w
		WHERE w.id = d.workload_id AND d.id = ANY($1::uuid[]) AND d.status <> 'deleting'
		  AND `+edgeNode+` = $2::uuid`, domains, observed.NodeID, message)
	return err
}

func ApplyObservedEdge(ctx context.Context, pool *pgxpool.Pool, organizationID string, observed ObservedEdge, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}

	status := strings.TrimSpace(observed.Status)
	if status == "" {
		status = "failed"
	}
	snapshotStatus := status
	if status == "active" {
		snapshotStatus = "active"
	} else if status == "rolled_back" {
		snapshotStatus = "rolled_back"
	} else {
		snapshotStatus = "failed"
	}

	_, err = tx.Exec(ctx, `
		UPDATE edge_snapshots SET status = $3, message = $4
		WHERE organization_id = $1::uuid AND generation = $2`,
		organizationID, observed.Generation, snapshotStatus, observed.Message)
	if err != nil {
		return err
	}

	// Agents say it with this text since the first version.
	noProxy := observed.NodeID != "" && strings.HasPrefix(observed.Message, "caddy admin unreachable")
	if noProxy {
		observed.RouteStatuses = nil
	}
	for domainID, routeStatus := range observed.RouteStatuses {
		routeStatus = strings.TrimSpace(routeStatus)
		switch routeStatus {
		case "active":
			_, _ = tx.Exec(ctx, `
				UPDATE domain_routes SET status = 'active', last_error = '', updated_at = NOW()
				WHERE id = $1::uuid AND status <> 'deleting'`, domainID)
		case "deleted":
			// The proxy also drops the route of an application that is stopped or not ready.
			// That domain is still wanted: "pending" publishes it again when it is back (#293).
			_, _ = tx.Exec(ctx, `DELETE FROM domain_routes WHERE id = $1::uuid AND status = 'deleting'`, domainID)
			_, _ = tx.Exec(ctx, `
				UPDATE domain_routes SET status = 'pending', updated_at = NOW()
				WHERE id = $1::uuid AND status <> 'pending'`, domainID)
		case "failed":
			_, _ = tx.Exec(ctx, `
				UPDATE domain_routes SET status = 'failed', last_error = $2, updated_at = NOW()
				WHERE id = $1::uuid AND status <> 'deleting'`, domainID, observed.Message)
		}
	}

	if observed.NodeID != "" && !noProxy {
		if _, err := tx.Exec(ctx, `UPDATE nodes SET edge_state = 'ready' WHERE id = $1::uuid AND edge_state <> 'ready'`, observed.NodeID); err != nil {
			return err
		}
	}
	// The node applied nothing. Only its own domains stop: the others are on other servers (#593).
	if len(observed.RouteStatuses) == 0 && (status == "failed" || status == "rolled_back") {
		if err := failNodeDomains(ctx, tx, observed, noProxy); err != nil {
			return err
		}
	}

	if status == "active" || status == "rolled_back" || status == "failed" {
		_ = writeAudit(ctx, tx, organizationID, "edge."+status, "edge", fmt.Sprintf("%d", observed.Generation), actor, map[string]string{
			"message": observed.Message,
		})
	}
	return tx.Commit(ctx)
}

func LatestActiveEdgeConfig(ctx context.Context, pool *pgxpool.Pool, tenantID string) (string, int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return "", 0, err
	}
	var config string
	var generation int64
	err = tx.QueryRow(ctx, `
		SELECT config_json, generation FROM edge_snapshots
		WHERE organization_id = $1::uuid AND status = 'active'
		ORDER BY generation DESC LIMIT 1`, tenantID).Scan(&config, &generation)
	if err == pgx.ErrNoRows {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	return config, generation, tx.Commit(ctx)
}

func SaveEdgeConfigSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID string, generation int64, configJSON string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE edge_snapshots SET config_json = $3
		WHERE organization_id = $1::uuid AND generation = $2`, tenantID, generation, configJSON)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// nextEdgeGeneration asks the proxies to read their routes again. One at a time: with the same number, one of
// two transactions fails, and a node that reported lost all of its report (#679).
func nextEdgeGeneration(ctx context.Context, tx pgx.Tx, tenantID, message string) (generation int64, err error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('norix_edge:' || $1))`, tenantID); err != nil {
		return 0, fmt.Errorf("lock the edge generation: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO edge_snapshots (organization_id, generation, status, message)
		SELECT $1::uuid, COALESCE(MAX(generation), 0) + 1, 'pending', $2 FROM edge_snapshots WHERE organization_id = $1::uuid
		RETURNING generation`, tenantID, message).Scan(&generation); err != nil {
		return 0, fmt.Errorf("bump edge generation: %w", err)
	}
	return generation, nil
}
