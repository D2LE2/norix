package db

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each one keeps what it could not send on the disk of each node.
const maxLogDrains = 10

// ErrLogDrain says what is wrong with a drain. Its text is for the user.
var ErrLogDrain = errors.New("")

// ErrLogDrainNotFound also covers a project or an app of another organization.
var ErrLogDrainNotFound = errors.New("log drain, project or app not found")

func drainError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrLogDrain}, args...)...)
}

// LogDrain is a place outside of Norix for the logs, the metrics and the traces of the apps, and for what the
// commands of the sandboxes write (#481).
type LogDrain struct {
	ID, Name, ProjectID, WorkloadID, Kind, Target string
	Logs, Metrics, Traces, Sandboxes, Enabled     bool
	SandboxTraces                                 bool // what happens in them (#489)
	Nodes                                         []LogDrainNode
	Config                                        LogDrainConfig
}

// LogDrainConfig is saved encrypted. Only the nodes that send something receive it.
type LogDrainConfig struct {
	Address       string            `json:"address"`
	Headers       map[string]string `json:"headers,omitempty"`
	SigningSecret string            `json:"signing_secret,omitempty"`
}

type LogDrainNode struct {
	NodeID, NodeName                    string
	Sent, Dropped, Failed, WaitingBytes int64
	LastError                           string
	LastSentAt                          *time.Time
	ReportedAt                          time.Time
}

var (
	headerName = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,100}$`)
	// The agent writes these.
	reservedHeaders = []string{"host", "content-length", "content-type", "transfer-encoding", "connection", "x-norix-signature", "x-norix-delivery"}
)

func (d *LogDrain) check() error {
	d.Name = strings.TrimSpace(d.Name)
	switch {
	case d.Name == "" || len(d.Name) > 80:
		return drainError("write a name of 80 characters at most")
	case !slices.Contains([]string{"http", "syslog", "otlp"}, d.Kind):
		return drainError("the kind is http, syslog or otlp")
	case !d.Logs && !d.Metrics && !d.Traces && !d.Sandboxes && !d.SandboxTraces:
		return drainError("choose what to send: logs, metrics, traces, sandboxes or sandbox traces")
	case d.Kind != "otlp" && (d.Metrics || d.Traces || d.SandboxTraces):
		return drainError("metrics and traces need the kind otlp")
	case d.Traces && d.ProjectID == "":
		return drainError("traces need a project: its apps receive the address and its headers")
	case d.WorkloadID != "" && d.ProjectID == "":
		return drainError("an app needs its project")
	case (d.Sandboxes || d.SandboxTraces) && d.WorkloadID != "":
		return drainError("the sandboxes are not of an app: choose a project, or everything")
	}
	return nil
}

func (c *LogDrainConfig) check(kind string) (target string, err error) {
	c.Address = strings.TrimSpace(c.Address)
	address := c.Address
	if kind == "syslog" {
		host, port, err := net.SplitHostPort(address)
		if number, portErr := strconv.Atoi(port); err != nil || portErr != nil || host == "" || number < 1 || number > 65535 {
			return "", drainError("the address of syslog is like logs.example.com:6514")
		}
		if len(c.Headers) > 0 {
			return "", drainError("syslog has no headers")
		}
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || kind == "syslog" && parsed.Path != "" || parsed.Fragment != "" {
		return "", drainError("the address is not valid")
	}
	if kind == "otlp" {
		if parsed.RawQuery != "" {
			return "", drainError("the address of otlp has no question mark: Norix adds /v1/logs and the others to it")
		}
		c.Address = strings.TrimRight(c.Address, "/")
	}
	if err := gitssrf.PolicyFromEnv().ValidateWebhookURL(address); err != nil {
		return "", drainError("the address cannot be used: %v", err)
	}
	if len(c.Headers) > 10 {
		return "", drainError("10 headers at most")
	}
	for name, value := range c.Headers {
		if !headerName.MatchString(name) || slices.Contains(reservedHeaders, strings.ToLower(name)) {
			return "", drainError("the header %q cannot be used", name)
		}
		if value == "" || len(value) > 4096 || strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' }) {
			return "", drainError("the value of the header %q is not valid", name)
		}
	}
	if kind == "syslog" {
		return c.Address, nil
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

const drainColumns = `d.id::text, d.name, COALESCE(d.project_id::text, ''), COALESCE(d.workload_id::text, ''), d.kind, d.target_hint,
	d.logs, d.metrics, d.traces, d.sandboxes, d.sandbox_traces, d.enabled, d.config_ciphertext, d.config_nonce`

func scanDrain(row pgx.CollectableRow) (LogDrain, error) {
	var d LogDrain
	var ciphertext, nonce []byte
	if err := row.Scan(&d.ID, &d.Name, &d.ProjectID, &d.WorkloadID, &d.Kind, &d.Target,
		&d.Logs, &d.Metrics, &d.Traces, &d.Sandboxes, &d.SandboxTraces, &d.Enabled, &ciphertext, &nonce); err != nil {
		return d, err
	}
	plain, err := openVariableValue(ciphertext, nonce)
	if err == nil {
		err = json.Unmarshal([]byte(plain), &d.Config)
	}
	if err != nil {
		return d, drainError("the drain %q cannot be read: it was saved with another NORIX_BUILD_SECRETS_KEY. Save its address again", d.Name)
	}
	return d, nil
}

// ListLogDrains gives all of them, or the ones that take something from a project.
func ListLogDrains(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (drains []LogDrain, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+drainColumns+` FROM log_drains d
			WHERE $1 = '' OR d.project_id IS NULL OR d.project_id::text = $1 ORDER BY d.created_at`, projectID)
		if err != nil {
			return err
		}
		if drains, err = pgx.CollectRows(rows, scanDrain); err != nil {
			return err
		}
		index := map[string]*LogDrain{}
		for i := range drains {
			index[drains[i].ID] = &drains[i]
		}
		rows, err = tx.Query(ctx, `
			SELECT s.drain_id::text, s.node_id::text, n.name, s.sent, s.dropped, s.failed, s.waiting_bytes, s.last_error, s.last_sent_at, s.updated_at
			FROM log_drain_nodes s JOIN nodes n ON n.id = s.node_id ORDER BY n.name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var n LogDrainNode
			if err := rows.Scan(&id, &n.NodeID, &n.NodeName, &n.Sent, &n.Dropped, &n.Failed, &n.WaitingBytes, &n.LastError, &n.LastSentAt, &n.ReportedAt); err != nil {
				return err
			}
			if drain := index[id]; drain != nil {
				drain.Nodes = append(drain.Nodes, n)
			}
		}
		return rows.Err()
	})
	return drains, err
}

// SaveLogDrain creates a drain, or changes one. Without an address it keeps the one before, with its headers.
// The key of the signature comes back only when it is new.
func SaveLogDrain(ctx context.Context, pool *pgxpool.Pool, tenantID string, in LogDrain, newSecret bool, actor AuditActor) (out LogDrain, secret string, err error) {
	if err := in.check(); err != nil {
		return out, "", err
	}
	changed := in.ID == "" || in.Config.Address != ""
	if changed {
		// Before the transaction: it looks up the name.
		if in.Target, err = in.Config.check(in.Kind); err != nil {
			return out, "", err
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// Two people who save at once wait for each other, so the limit holds.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('log_drains:' || $1, 0))`, tenantID); err != nil {
			return err
		}
		var known bool // the foreign keys do not look at the organization
		if err := tx.QueryRow(ctx, `SELECT ($1 = '' OR EXISTS (SELECT 1 FROM projects WHERE id::text = $1))
			AND ($2 = '' OR EXISTS (SELECT 1 FROM workloads WHERE id::text = $2 AND project_id::text = $1))`, in.ProjectID, in.WorkloadID).Scan(&known); err != nil {
			return err
		}
		if !known {
			return ErrLogDrainNotFound
		}
		var old LogDrain
		if in.ID == "" {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM log_drains`).Scan(&count); err != nil {
				return err
			}
			if count >= maxLogDrains {
				return drainError("%d drains at most", maxLogDrains)
			}
		} else {
			rows, err := tx.Query(ctx, `SELECT `+drainColumns+` FROM log_drains d WHERE d.id::text = $1 FOR UPDATE`, in.ID)
			if err != nil {
				return err
			}
			old, err = pgx.CollectExactlyOneRow(rows, scanDrain)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrLogDrainNotFound
			}
			if err != nil && !(changed && errors.Is(err, ErrLogDrain)) {
				return err
			}
			if !changed {
				if old.Kind != in.Kind {
					return drainError("write the address when you change the kind")
				}
				in.Target, in.Config = old.Target, old.Config
			}
			in.Config.SigningSecret = old.Config.SigningSecret
		}
		if in.Kind != "http" {
			in.Config.SigningSecret = ""
		} else if in.Config.SigningSecret == "" || newSecret {
			secret = "norix_sig_" + rand.Text()
			in.Config.SigningSecret = secret
		}
		plain, err := json.Marshal(in.Config)
		if err != nil {
			return err
		}
		ciphertext, nonce, err := sealVariableValue(string(plain))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO log_drains (id, organization_id, project_id, workload_id, name, kind, target_hint, config_ciphertext, config_nonce, logs, metrics, traces, sandboxes, enabled, sandbox_traces)
			VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
			ON CONFLICT (id) DO UPDATE SET project_id = excluded.project_id, workload_id = excluded.workload_id, name = excluded.name,
				kind = excluded.kind, target_hint = excluded.target_hint, config_ciphertext = excluded.config_ciphertext, config_nonce = excluded.config_nonce,
				logs = excluded.logs, metrics = excluded.metrics, traces = excluded.traces, sandboxes = excluded.sandboxes, enabled = excluded.enabled, sandbox_traces = excluded.sandbox_traces, updated_at = NOW()
			RETURNING id::text`, in.ID, tenantID, in.ProjectID, in.WorkloadID, in.Name, in.Kind, in.Target, ciphertext, nonce,
			in.Logs, in.Metrics, in.Traces, in.Sandboxes, in.Enabled, in.SandboxTraces).Scan(&in.ID); err != nil {
			return err
		}
		out = in
		return writeAudit(ctx, tx, tenantID, "log_drain.saved", "log_drain", in.ID, actor, map[string]string{
			"name": in.Name, "kind": in.Kind, "target": in.Target, "project_id": in.ProjectID, "enabled": strconv.FormatBool(in.Enabled),
		})
	})
	return out, secret, err
}

func DeleteLogDrain(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM log_drains WHERE id::text = $1 RETURNING name`, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLogDrainNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "log_drain.deleted", "log_drain", id, actor, map[string]string{"name": name})
	})
}

// HasLogDrains is all that a node asks while nobody uses them.
func HasLogDrains(ctx context.Context, pool *pgxpool.Pool, tenantID string) (found bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM log_drains WHERE enabled AND (logs OR metrics OR sandboxes OR sandbox_traces))`).Scan(&found)
	})
	return found, err
}

// LogDrainApp is an app, a Compose app or a sandbox that a node runs.
type LogDrainApp struct {
	ID, Name, ProjectID, ProjectName, EnvironmentName string
	Sandbox                                           bool
}

// LogDrainsOfNode gives a node its apps, and only the drains that take something from them.
func LogDrainsOfNode(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (drains []LogDrain, apps []LogDrainApp, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT a.id::text, a.name, p.id::text, p.name, COALESCE(e.name, ''), a.sandbox
			FROM (
				SELECT w.id, w.name, w.project_id, w.environment_id, FALSE AS sandbox FROM workloads w
				WHERE EXISTS (SELECT 1 FROM workload_replicas r WHERE r.workload_id = w.id AND r.assigned_node_id = $1::uuid)
				UNION ALL
				SELECT s.id, s.name, s.project_id, s.environment_id, FALSE FROM compose_stacks s WHERE s.assigned_node_id = $1::uuid
				UNION ALL
				-- One can end before its node asks who it was.
				SELECT s.id, s.name, s.project_id, NULL, TRUE FROM sandboxes s
				WHERE s.node_id = $1::uuid AND (s.state NOT IN ('expired', 'deleted') OR s.updated_at > NOW() - INTERVAL '10 minutes')
			) a JOIN projects p ON p.id = a.project_id LEFT JOIN environments e ON e.id = a.environment_id`, nodeID)
		if err != nil {
			return err
		}
		if apps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LogDrainApp]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT `+drainColumns+` FROM log_drains d WHERE d.enabled AND (d.logs OR d.metrics OR d.sandboxes OR d.sandbox_traces) ORDER BY d.created_at`)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LogDrain, error) {
			d, err := scanDrain(row)
			if errors.Is(err, ErrLogDrain) {
				return LogDrain{}, nil // the others go on
			}
			return d, err
		})
		drains = slices.DeleteFunc(all, func(d LogDrain) bool {
			return d.ID == "" || !slices.ContainsFunc(apps, func(app LogDrainApp) bool {
				return (app.Sandbox && (d.Sandboxes || d.SandboxTraces) || !app.Sandbox && (d.Logs || d.Metrics)) &&
					(d.ProjectID == "" || d.ProjectID == app.ProjectID) && (d.WorkloadID == "" || d.WorkloadID == app.ID)
			})
		})
		return err
	})
	return drains, apps, err
}

// ReportLogDrains adds what a node did since its last report.
func ReportLogDrains(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, reports map[string]LogDrainNode) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		for _, id := range slices.Sorted(maps.Keys(reports)) {
			r := reports[id]
			// A drain that somebody deleted a moment ago has no row to add to.
			if _, err := tx.Exec(ctx, `
				INSERT INTO log_drain_nodes AS s (drain_id, node_id, organization_id, sent, dropped, failed, waiting_bytes, last_error, last_sent_at)
				SELECT d.id, $2::uuid, d.organization_id, $3, $4, $5, $6, $7, $8 FROM log_drains d WHERE d.id::text = $1
				ON CONFLICT (drain_id, node_id) DO UPDATE SET sent = s.sent + excluded.sent, dropped = s.dropped + excluded.dropped,
					failed = s.failed + excluded.failed, waiting_bytes = excluded.waiting_bytes, last_error = excluded.last_error,
					last_sent_at = COALESCE(excluded.last_sent_at, s.last_sent_at), updated_at = NOW()`,
				id, nodeID, max(r.Sent, 0), max(r.Dropped, 0), max(r.Failed, 0), max(r.WaitingBytes, 0), truncate(r.LastError, 300), r.LastSentAt); err != nil {
				return err
			}
		}
		return tellLateDrains(ctx, tx, tenantID, nodeID)
	})
}

// tellLateDrains writes to people once for each time that a destination stops receiving.
func tellLateDrains(ctx context.Context, tx pgx.Tx, tenantID, nodeID string) error {
	rows, err := tx.Query(ctx, `
		SELECT d.id::text, d.name, n.name, s.last_error, COALESCE(s.last_sent_at, d.created_at)
		FROM log_drain_nodes s JOIN log_drains d ON d.id = s.drain_id JOIN nodes n ON n.id = s.node_id
		WHERE s.node_id = $1::uuid AND s.last_error <> '' AND s.waiting_bytes > 0
		  AND COALESCE(s.last_sent_at, d.created_at) < NOW() - make_interval(secs => $2)`, nodeID, auditLate.Seconds())
	if err != nil {
		return err
	}
	type late struct {
		ID, Name, Node, Problem string
		Since                   time.Time
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[late])
	if err != nil {
		return err
	}
	for _, d := range found {
		message := fmt.Sprintf("the logs of the node %q do not arrive at %q: %s", d.Node, d.Name, d.Problem)
		if err := EnqueueNotification(ctx, tx, tenantID, "", "export.late", fmt.Sprintf("export.late:%s:%s:%d", d.ID, nodeID, d.Since.Unix()), map[string]string{
			"event": "export.late", "message": message,
		}); err != nil {
			return err
		}
	}
	return nil
}

// tracesEnvironment adds the variables that the libraries of OpenTelemetry read, so an app sends its traces
// itself. The ones of the app win: whoever wrote them wants another place.
func tracesEnvironment(ctx context.Context, tx pgx.Tx, in ResolveWorkloadEnvInput, env map[string]string) error {
	rows, err := tx.Query(ctx, `SELECT `+drainColumns+` FROM log_drains d WHERE d.enabled AND d.traces AND d.project_id = $1::uuid
		AND (d.workload_id IS NULL OR d.workload_id = $2::uuid) ORDER BY d.workload_id NULLS LAST, d.created_at LIMIT 1`, in.ProjectID, in.WorkloadID)
	if err != nil {
		return err
	}
	drain, err := pgx.CollectExactlyOneRow(rows, scanDrain)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrLogDrain) {
		return nil // an app starts without its traces
	}
	if err != nil {
		return err
	}
	for name := range env {
		if strings.HasPrefix(name, "OTEL_EXPORTER_OTLP_") {
			return nil
		}
	}
	var headers []string
	for _, name := range slices.Sorted(maps.Keys(drain.Config.Headers)) {
		headers = append(headers, name+"="+url.PathEscape(drain.Config.Headers[name]))
	}
	values := map[string]string{
		"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": drain.Config.Address + "/v1/traces",
		"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL": "http/protobuf",
		"OTEL_RESOURCE_ATTRIBUTES":           "norix.project.id=" + in.ProjectID + ",norix.workload.id=" + in.WorkloadID,
	}
	if len(headers) > 0 {
		values["OTEL_EXPORTER_OTLP_TRACES_HEADERS"] = strings.Join(headers, ",")
	}
	for name, value := range values {
		if _, taken := env[name]; !taken {
			env[name] = value
		}
	}
	return nil
}

// withoutTraces are the variables of a release. The address and the key of a drain are not of the app: with
// a rollback they would stay in it, also after somebody changes or deletes the drain.
func withoutTraces(workload Workload) map[string]string {
	env := maps.Clone(workload.Environment)
	for _, name := range []string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "OTEL_EXPORTER_OTLP_TRACES_HEADERS", "OTEL_RESOURCE_ATTRIBUTES"} {
		if _, own := workload.OwnEnvironment[name]; !own {
			delete(env, name)
		}
	}
	return env
}
