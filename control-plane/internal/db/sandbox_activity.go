package db

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What a node says of its sandboxes every 15 seconds (agent/src/sandbox_watch.rs). Everything here comes from
// a machine that runs code of others: the sizes have a limit, and only what is of that node counts.
type SandboxUse struct {
	Samples []SandboxSample  `json:"samples"`
	Reached []SandboxReached `json:"reached"`
	Signals []SandboxSignal  `json:"signals"`
}

type SandboxSample struct {
	ID       string `json:"id"`
	CPUUs    int64  `json:"cpu_us"`
	Memory   int64  `json:"memory"`
	Disk     int64  `json:"disk"`
	Sent     int64  `json:"sent"`
	Received int64  `json:"received"`
}

// SandboxReached is one destination, and how many times a sandbox went there or could not.
type SandboxReached struct {
	ID      string    `json:"id"`
	To      string    `json:"to"`
	Port    int32     `json:"port"`
	Allowed bool      `json:"allowed"`
	Count   int64     `json:"count"`
	Bytes   int64     `json:"bytes"`
	FirstAt time.Time `json:"-"`
	LastAt  time.Time `json:"-"`
}

type SandboxSignal struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// SandboxLimits are of an organization (#409). In the mode "watch", the node only says what goes over them.
type SandboxLimits struct {
	Mode         string `json:"mode"`
	Connections  int32  `json:"connections"`
	Mbit         int32  `json:"mbit"`
	Destinations int32  `json:"destinations"`
	Enforce      bool   `json:"enforce"`
}

const (
	SandboxLimitsWatch = "watch"
	SandboxLimitsLimit = "limit"
	SandboxLimitsStop  = "stop"

	// A sandbox that looks for destinations without end does not fill the database.
	mostReached = 2000
	// Between two samples. After a longer silence nobody knows what it did.
	longestSample = 2 * time.Minute
)

// SandboxHistory is NORIX_SANDBOX_HISTORY_DAYS: how long the events and the destinations stay. What was used stays
// for 400 days, to compare a month with the one of a year ago.
func SandboxHistory() int {
	if days, err := strconv.Atoi(os.Getenv("NORIX_SANDBOX_HISTORY_DAYS")); err == nil && days > 0 {
		return days
	}
	return 30
}

// SaveSandboxUse adds what a node said, and returns the sandboxes that have to stop because of the limits.
func SaveSandboxUse(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, use SandboxUse) (stopped []string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		mine, err := querySandboxes(ctx, tx, `WHERE s.node_id = $1::uuid AND s.state NOT IN ('expired', 'deleted')`, nodeID)
		if err != nil {
			return err
		}
		here := make(map[string]Sandbox, len(mine))
		for _, item := range mine {
			here[item.ID] = item
		}
		batch := &pgx.Batch{}
		for _, sample := range use.Samples {
			item, ok := here[sample.ID]
			if !ok || min(sample.CPUUs, sample.Memory, sample.Disk, sample.Sent, sample.Received) < 0 {
				continue
			}
			// The difference with the sample before: a counter that is smaller started again.
			batch.Queue(`
				WITH before AS (SELECT * FROM sandbox_samples WHERE sandbox_id = $1::uuid),
				passed AS (
					SELECT LEAST(GREATEST(EXTRACT(EPOCH FROM NOW() - COALESCE((SELECT sampled_at FROM before), NOW())), 0), $10)::float8 AS seconds,
						CASE WHEN $5 >= b.cpu_us THEN $5 - b.cpu_us ELSE $5 END AS cpu,
						CASE WHEN $8 >= b.sent_bytes THEN $8 - b.sent_bytes ELSE $8 END AS sent,
						CASE WHEN $9 >= b.received_bytes THEN $9 - b.received_bytes ELSE $9 END AS received
					FROM (SELECT COALESCE((SELECT cpu_us FROM before), 0) AS cpu_us, COALESCE((SELECT sent_bytes FROM before), 0) AS sent_bytes,
						COALESCE((SELECT received_bytes FROM before), 0) AS received_bytes) b
				), sample AS (
					INSERT INTO sandbox_samples (sandbox_id, organization_id, sampled_at, cpu_us, memory_bytes, disk_bytes, sent_bytes, received_bytes)
					VALUES ($1::uuid, $2::uuid, NOW(), $5, $6, $7, $8, $9)
					ON CONFLICT (sandbox_id) DO UPDATE SET sampled_at = NOW(), cpu_us = $5, memory_bytes = $6, disk_bytes = $7, sent_bytes = $8, received_bytes = $9,
						cpu_percent = COALESCE((SELECT cpu / NULLIF(seconds, 0) / 10000 / $11 FROM passed), 0)
				)
				INSERT INTO sandbox_usage (organization_id, project_id, sandbox_id, sandbox_name, day, running_seconds, cpu_seconds, memory_mb_seconds, disk_mb_seconds, sent_bytes, received_bytes)
				SELECT $2::uuid, $3::uuid, $1::uuid, $4, (NOW() AT TIME ZONE 'UTC')::date, seconds, cpu / 1e6, seconds * $6 / 1048576.0, seconds * $7 / 1048576.0, sent, received FROM passed
				ON CONFLICT (sandbox_id, day) DO UPDATE SET running_seconds = sandbox_usage.running_seconds + EXCLUDED.running_seconds,
					cpu_seconds = sandbox_usage.cpu_seconds + EXCLUDED.cpu_seconds, memory_mb_seconds = sandbox_usage.memory_mb_seconds + EXCLUDED.memory_mb_seconds,
					disk_mb_seconds = sandbox_usage.disk_mb_seconds + EXCLUDED.disk_mb_seconds, sent_bytes = sandbox_usage.sent_bytes + EXCLUDED.sent_bytes,
					received_bytes = sandbox_usage.received_bytes + EXCLUDED.received_bytes`,
				item.ID, tenantID, item.ProjectID, item.Name, sample.CPUUs, sample.Memory, sample.Disk, sample.Sent, sample.Received,
				longestSample.Seconds(), float64(max(item.CPU, 1)))
		}
		for _, to := range use.Reached {
			if _, ok := here[to.ID]; !ok || min(to.Count, to.Bytes) < 0 || to.Port < 0 || to.Port > 65535 {
				continue
			}
			name := truncateText(strings.ToValidUTF8(strings.ReplaceAll(to.To, "\x00", ""), "?"), 253)
			batch.Queue(`
				INSERT INTO sandbox_reached (organization_id, sandbox_id, destination, port, allowed, attempts, sent_bytes)
				SELECT $1::uuid, $2::uuid, $3, $4, $5, $6, $7
				WHERE (SELECT COUNT(*) FROM sandbox_reached WHERE sandbox_id = $2::uuid) < $8
				   OR EXISTS (SELECT 1 FROM sandbox_reached WHERE sandbox_id = $2::uuid AND destination = $3 AND port = $4 AND allowed = $5)
				ON CONFLICT (sandbox_id, destination, port, allowed) DO UPDATE SET attempts = sandbox_reached.attempts + EXCLUDED.attempts,
					sent_bytes = sandbox_reached.sent_bytes + EXCLUDED.sent_bytes, last_at = NOW()`,
				tenantID, to.ID, name, to.Port, to.Allowed, to.Count, to.Bytes, mostReached)
		}
		limits, err := sandboxLimits(ctx, tx)
		if err != nil {
			return err
		}
		said := map[string]bool{}
		for _, signal := range use.Signals {
			// One of each kind for each sandbox in a message: a node that somebody controls cannot fill the database.
			once := signal.ID + signal.Kind
			if _, ok := here[signal.ID]; !ok || said[once] || !slices.Contains([]string{"connections", "bandwidth", "scan", "mining"}, signal.Kind) {
				continue
			}
			said[once] = true
			detail := truncateText(signal.Kind+": "+strings.ToValidUTF8(strings.ReplaceAll(signal.Detail, "\x00", ""), "?"), 300)
			batch.Queue(`INSERT INTO sandbox_events (organization_id, sandbox_id, kind, detail) VALUES ($1::uuid, $2::uuid, 'signal', $3)`, tenantID, signal.ID, detail)
			if limits.Mode == SandboxLimitsStop {
				batch.Queue(`UPDATE sandboxes SET state = 'stopping', state_message = $2, pool_ready = FALSE, updated_at = NOW() WHERE id = $1::uuid AND state = 'running'`,
					signal.ID, "it went over the limits of the organization: "+detail)
				stopped = append(stopped, here[signal.ID].Name)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	return stopped, err
}

func sandboxLimits(ctx context.Context, tx pgx.Tx) (limits SandboxLimits, err error) {
	limits = SandboxLimits{Mode: SandboxLimitsWatch, Connections: 1000, Destinations: 300}
	rows, err := tx.Query(ctx, `SELECT mode, connections, mbit, destinations FROM sandbox_limits`)
	if err != nil {
		return limits, err
	}
	var own SandboxLimits
	if _, err := pgx.ForEachRow(rows, []any{&own.Mode, &own.Connections, &own.Mbit, &own.Destinations}, func() error {
		limits = own
		return nil
	}); err != nil {
		return limits, err
	}
	limits.Enforce = limits.Mode != SandboxLimitsWatch
	return limits, nil
}

func GetSandboxLimits(ctx context.Context, pool *pgxpool.Pool, tenantID string) (limits SandboxLimits, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		limits, err = sandboxLimits(ctx, tx)
		return err
	})
	return limits, err
}

func SetSandboxLimits(ctx context.Context, pool *pgxpool.Pool, tenantID string, limits SandboxLimits, actor AuditActor) error {
	if limits.Mode != SandboxLimitsWatch && limits.Mode != SandboxLimitsLimit && limits.Mode != SandboxLimitsStop {
		return fmt.Errorf("%w: the mode must be watch, limit or stop", ErrInvalidSandbox)
	}
	for name, value := range map[string]int32{"connections": limits.Connections, "mbit": limits.Mbit, "destinations": limits.Destinations} {
		if value < 0 || value > 1_000_000 {
			return fmt.Errorf("%w: %s must be between 0, for no limit, and 1000000", ErrInvalidSandbox, name)
		}
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sandbox_limits (organization_id, mode, connections, mbit, destinations) VALUES ($1::uuid, $2, $3, $4, $5)
			ON CONFLICT (organization_id) DO UPDATE SET mode = $2, connections = $3, mbit = $4, destinations = $5, updated_at = NOW()`,
			tenantID, limits.Mode, limits.Connections, limits.Mbit, limits.Destinations); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.limits", "organization", tenantID, actor, map[string]string{
			"mode": limits.Mode, "connections": fmt.Sprint(limits.Connections), "mbit": fmt.Sprint(limits.Mbit), "destinations": fmt.Sprint(limits.Destinations),
		})
	})
}

type SandboxEvent struct {
	ID        int64
	Kind      string
	Detail    string
	CreatedAt time.Time
}

// AddSandboxEvent writes something that is not a change of its state.
func AddSandboxEvent(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID, kind, detail string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO sandbox_events (organization_id, sandbox_id, kind, detail) VALUES ($1::uuid, $2::uuid, $3, $4)`,
			tenantID, sandboxID, kind, truncateText(detail, 300))
		return err
	})
}

// SandboxEventOf is one of any sandbox of the organization.
type SandboxEventOf struct {
	SandboxEvent
	SandboxID, SandboxName string
}

// SandboxEventsAtOnce is the most that SandboxEventsAfter returns.
const SandboxEventsAtOnce = 500

// SandboxEventsAfter returns the oldest first, of one sandbox or of all of them.
func SandboxEventsAfter(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, after int64) (events []SandboxEventOf, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT e.id, e.kind, e.detail, e.created_at, e.sandbox_id::text, COALESCE((SELECT s.name FROM sandboxes s WHERE s.id = e.sandbox_id), '') FROM sandbox_events e
			WHERE e.id > $2 AND ($1 = '' OR e.sandbox_id::text = $1) ORDER BY e.id LIMIT $3`, sandboxID, after, SandboxEventsAtOnce)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (e SandboxEventOf, err error) {
			return e, row.Scan(&e.ID, &e.Kind, &e.Detail, &e.CreatedAt, &e.SandboxID, &e.SandboxName)
		})
		return err
	})
	return events, err
}

// LastSandboxEvent is the newest one of the organization, or 0.
func LastSandboxEvent(ctx context.Context, pool *pgxpool.Pool, tenantID string) (id int64, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM sandbox_events`).Scan(&id)
	})
	return id, err
}

// ListSandboxEvents returns the newest first, before one of them if it is not 0. Also of a sandbox that ended.
func ListSandboxEvents(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, before int64, most int32) (events []SandboxEvent, err error) {
	if most <= 0 || most > 500 {
		most = 100
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, kind, detail, created_at FROM sandbox_events
			WHERE sandbox_id::text = $1 AND ($2 = 0 OR id < $2) ORDER BY id DESC LIMIT $3`, sandboxID, before, most)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SandboxEvent])
		return err
	})
	return events, err
}

func ListSandboxReached(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, denied bool) (reached []SandboxReached, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT sandbox_id::text, destination, port, allowed, attempts, sent_bytes, first_at, last_at FROM sandbox_reached
			WHERE sandbox_id::text = $1 AND ($2 = FALSE OR NOT allowed) ORDER BY last_at DESC, destination LIMIT 500`, sandboxID, denied)
		if err != nil {
			return err
		}
		reached, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SandboxReached])
		return err
	})
	return reached, err
}

// SandboxUsage is what one sandbox, or a project, used between two days.
type SandboxUsage struct {
	SandboxID, SandboxName, ProjectID, Day string

	RunningSeconds, CPUSeconds, MemoryMBSeconds, DiskMBSeconds float64

	SentBytes, ReceivedBytes int64
}

// ListSandboxUsage adds up the days from one to another, both included, by sandbox, project or day.
func ListSandboxUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string, from, to time.Time, by string) (usage []SandboxUsage, err error) {
	columns, group := `'', '', project_id::text, ''`, `project_id`
	switch by {
	case "sandbox":
		columns, group = `sandbox_id::text, MAX(sandbox_name), project_id::text, ''`, `sandbox_id, project_id`
	case "day":
		columns, group = `'', '', '', day::text`, `day`
	case "", "project":
	default:
		return nil, fmt.Errorf("%w: by must be project, sandbox or day", ErrInvalidSandbox)
	}
	if to.Before(from) || to.Sub(from) > 400*24*time.Hour {
		return nil, fmt.Errorf("%w: from must be before to, and at most 400 days", ErrInvalidSandbox)
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+columns+`, SUM(running_seconds), SUM(cpu_seconds), SUM(memory_mb_seconds), SUM(disk_mb_seconds), SUM(sent_bytes)::bigint, SUM(received_bytes)::bigint
			FROM sandbox_usage WHERE day BETWEEN $1::date AND $2::date AND ($3 = '' OR project_id::text = $3)
			GROUP BY `+group+` ORDER BY SUM(cpu_seconds) DESC, `+group+` LIMIT 1000`, from.UTC().Format(time.DateOnly), to.UTC().Format(time.DateOnly), projectID)
		if err != nil {
			return err
		}
		usage, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (u SandboxUsage, err error) {
			return u, row.Scan(&u.SandboxID, &u.SandboxName, &u.ProjectID, &u.Day, &u.RunningSeconds, &u.CPUSeconds, &u.MemoryMBSeconds, &u.DiskMBSeconds, &u.SentBytes, &u.ReceivedBytes)
		})
		return err
	})
	return usage, err
}

// SandboxNow is the last sample of one that is running.
type SandboxNow struct {
	ID, Name, ProjectID, State, Tier, NodeName string

	CPUPercent                                    float64
	CPUUs, Memory, Disk, SentBytes, ReceivedBytes int64
}

// SandboxesNow has every sandbox that did not end, and zeros when its node said nothing in the last two minutes.
func SandboxesNow(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (all []SandboxNow, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT s.id::text, s.name, s.project_id::text, s.state, s.tier, COALESCE(n.name, ''), COALESCE(p.cpu_percent, 0), COALESCE(p.cpu_us, 0),
				COALESCE(p.memory_bytes, 0), COALESCE(p.disk_bytes, 0), COALESCE(p.sent_bytes, 0), COALESCE(p.received_bytes, 0)
			FROM sandboxes s LEFT JOIN nodes n ON n.id = s.node_id
			LEFT JOIN sandbox_samples p ON p.sandbox_id = s.id AND s.state = 'running' AND p.sampled_at > NOW() - INTERVAL '2 minutes'
			WHERE s.state NOT IN ('expired', 'deleted') AND ($1 = '' OR s.id::text = $1) ORDER BY s.created_at`, sandboxID)
		if err != nil {
			return err
		}
		all, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (s SandboxNow, err error) {
			return s, row.Scan(&s.ID, &s.Name, &s.ProjectID, &s.State, &s.Tier, &s.NodeName, &s.CPUPercent, &s.CPUUs, &s.Memory, &s.Disk, &s.SentBytes, &s.ReceivedBytes)
		})
		return err
	})
	return all, err
}

// ForgetOldSandboxActivity deletes what is older than its time.
func ForgetOldSandboxActivity(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		for _, query := range []string{
			`DELETE FROM sandbox_events WHERE created_at < NOW() - $1::int * INTERVAL '1 day'`,
			`DELETE FROM notification_outbox WHERE event_kind = 'sandbox.changed' AND status IN ('delivered', 'failed') AND updated_at < NOW() - LEAST($1::int, 7) * INTERVAL '1 day'`,
			`DELETE FROM sandbox_reached WHERE last_at < NOW() - $1::int * INTERVAL '1 day'`,
		} {
			if _, err := tx.Exec(ctx, query, SandboxHistory()); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DELETE FROM sandbox_usage WHERE day < NOW() - INTERVAL '400 days'`)
		return err
	})
}
