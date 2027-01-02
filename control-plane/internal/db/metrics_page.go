package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MetricRetention is how long the samples of the nodes and of the apps stay. usage_quarters has what was before.
const MetricRetention = 2 * time.Hour

// MetricPoint is what a node used during one step of the period: a minute, a quarter of an hour or an hour.
type MetricPoint struct {
	At           int64   `json:"at"`
	CPU          float64 `json:"cpu"`
	MemoryFreeMB float64 `json:"memory_free_mb"`
}

// NodeMetrics is a node during a period. A step without samples has no point: the node did not report.
type NodeMetrics struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Status        string  `json:"status"`
	CPU           float64 `json:"cpu"`
	MemoryTotalMB int64   `json:"memory_total_mb"`
	MemoryFreeMB  int64   `json:"memory_free_mb"`
	DiskFreeMB    int64   `json:"disk_free_mb"`
	DiskTotalMB   int64   `json:"disk_total_mb"` // 0: its agent does not say it
	DiskAlert     string  `json:"disk_alert"`    // low or critical
	// LastSeen is in seconds since 1970. 0: never.
	LastSeen int64         `json:"last_seen"`
	Points   []MetricPoint `json:"points"`
	CPUPeak  *UsagePeak    `json:"cpu_peak"`
	// MemoryPeak is the memory that it used, in MB.
	MemoryPeak *UsagePeak `json:"memory_peak"`
}

// AppMetrics is the highest use of an app, of a Compose app or of a database during a period. With several replicas, the one that used most.
type AppMetrics struct {
	Kind        string  `json:"kind"` // app, compose or database
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	ProjectID   string  `json:"project_id"`
	Project     string  `json:"project"`
	Environment string  `json:"environment"`
	CPU         float64 `json:"cpu"`
	Memory      int64   `json:"memory"`
	MemoryLimit int64   `json:"memory_limit"` // the one that it has now; 0: without a limit
	// Only of a Compose app. Each of its services has a limit, and one can be near it during the last hour.
	Services int  `json:"services"`
	Low      bool `json:"low"`
}

// RecentFailure is an alert with the name of what failed. The name is empty when it no longer exists.
type RecentFailure struct {
	ID           int64     `json:"id"`
	Kind         string    `json:"kind"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	Name         string    `json:"name"`
	ProjectID    string    `json:"project_id"` // only for an app
	At           time.Time `json:"at"`
}

// MetricsPage is what the page of the metrics shows.
type MetricsPage struct {
	Period string `json:"period"`
	// Step is the time between two points, in seconds.
	Step  int64         `json:"step"`
	Nodes []NodeMetrics `json:"nodes"`
	// Apps has the five that used most memory.
	Apps     []AppMetrics    `json:"apps"`
	Failures []RecentFailure `json:"failures"`
}

func GetMetricsPage(ctx context.Context, pool *pgxpool.Pool, organizationID string, period MetricsPeriod) (MetricsPage, error) {
	page := MetricsPage{Period: period.Name, Step: int64(period.step.Seconds()), Nodes: []NodeMetrics{}, Apps: []AppMetrics{}, Failures: []RecentFailure{}}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return page, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return page, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, name, status, COALESCE(cpu_usage_percent, 0)::float8, COALESCE(memory_total_mb, 0)::bigint,
		       COALESCE(memory_free_mb, 0)::bigint, COALESCE(disk_free_mb, 0)::bigint, disk_total_mb, disk_alert,
		       COALESCE(EXTRACT(EPOCH FROM last_seen_at), 0)::bigint
		FROM nodes WHERE organization_id = $1::uuid ORDER BY name, id`, organizationID)
	if err != nil {
		return page, fmt.Errorf("list the nodes of the metrics: %w", err)
	}
	page.Nodes, err = pgx.AppendRows(page.Nodes, rows, func(row pgx.CollectableRow) (NodeMetrics, error) {
		node := NodeMetrics{Points: []MetricPoint{}}
		return node, row.Scan(&node.ID, &node.Name, &node.Status, &node.CPU, &node.MemoryTotalMB, &node.MemoryFreeMB, &node.DiskFreeMB, &node.DiskTotalMB, &node.DiskAlert, &node.LastSeen)
	})
	if err != nil {
		return page, fmt.Errorf("read the nodes of the metrics: %w", err)
	}
	byID := make(map[string]*NodeMetrics, len(page.Nodes))
	for i := range page.Nodes {
		byID[page.Nodes[i].ID] = &page.Nodes[i]
	}

	rows, err = usageSteps(ctx, tx, period, `
		SELECT resource_id::text, EXTRACT(EPOCH FROM at)::bigint, cpu_avg, memory_avg / 1048576, cpu_max, EXTRACT(EPOCH FROM cpu_max_at)::bigint,
		       memory_max / 1048576.0, EXTRACT(EPOCH FROM memory_max_at)::bigint
		FROM steps WHERE kind = 'node' ORDER BY at`)
	if err != nil {
		return page, fmt.Errorf("list the samples: %w", err)
	}
	var nodeID string
	var point MetricPoint
	var used float64
	var cpu, memory UsagePeak
	if _, err := pgx.ForEachRow(rows, []any{&nodeID, &point.At, &point.CPU, &used, &cpu.Value, &cpu.At, &memory.Value, &memory.At}, func() error {
		node := byID[nodeID]
		if node == nil {
			return nil
		}
		point.MemoryFreeMB = float64(node.MemoryTotalMB) - used
		node.Points = append(node.Points, point)
		node.CPUPeak, node.MemoryPeak = higher(node.CPUPeak, cpu), higher(node.MemoryPeak, memory)
		return nil
	}); err != nil {
		return page, fmt.Errorf("read the samples: %w", err)
	}

	rows, err = usageSteps(ctx, tx, period, `
		SELECT a.kind, a.resource_id::text, r.name, p.id::text, p.name, COALESCE(e.name, ''), a.cpu, a.memory, a.memory_limit, r.services,
		       a.kind = 'compose' AND EXISTS (SELECT FROM usage_samples s WHERE s.stack_id = a.resource_id AND s.ts > NOW() - INTERVAL '1 hour'
		                                      AND s.memory_limit_bytes > 0 AND s.memory_bytes >= 0.9 * s.memory_limit_bytes)
		FROM (SELECT kind, resource_id, MAX(cpu_max) AS cpu, MAX(memory_max) AS memory, (array_agg(memory_limit ORDER BY at DESC))[1] AS memory_limit
		      FROM steps WHERE kind <> 'node' GROUP BY 1, 2) a
		JOIN (SELECT 'app' AS kind, id, name, project_id, environment_id, status, 0 AS services FROM workloads
		      UNION ALL SELECT 'database', id, name, project_id, environment_id, status, 0 FROM managed_databases
		      UNION ALL SELECT 'compose', id, name, project_id, environment_id, CASE desired_action WHEN 'down' THEN 'deleting' ELSE status END, jsonb_array_length(services) FROM compose_stacks) r
		  ON r.kind = a.kind AND r.id = a.resource_id AND r.status <> 'deleting'
		JOIN projects p ON p.id = r.project_id LEFT JOIN environments e ON e.id = r.environment_id
		ORDER BY a.memory DESC, r.name LIMIT 5`)
	if err != nil {
		return page, fmt.Errorf("list the apps of the metrics: %w", err)
	}
	if page.Apps, err = pgx.AppendRows(page.Apps, rows, pgx.RowToStructByPos[AppMetrics]); err != nil {
		return page, fmt.Errorf("read the apps of the metrics: %w", err)
	}

	rows, err = tx.Query(ctx, `
		SELECT e.id, e.kind, e.resource_type, e.resource_id, COALESCE(w.name, d.name, n.name, ''), COALESCE(w.project_id::text, ''), e.created_at
		FROM ops_alert_events e
		LEFT JOIN workloads w ON e.resource_type = 'workload' AND w.id::text = e.resource_id AND w.organization_id = e.organization_id
		LEFT JOIN managed_databases d ON e.resource_type = 'managed_database' AND d.id::text = e.resource_id AND d.organization_id = e.organization_id
		LEFT JOIN nodes n ON e.resource_type = 'node' AND n.id::text = e.resource_id AND n.organization_id = e.organization_id
		WHERE e.organization_id = $1::uuid AND e.created_at > NOW() - INTERVAL '7 days'
		ORDER BY e.id DESC LIMIT 10`, organizationID)
	if err != nil {
		return page, fmt.Errorf("list what failed: %w", err)
	}
	page.Failures, err = pgx.AppendRows(page.Failures, rows, func(row pgx.CollectableRow) (RecentFailure, error) {
		var item RecentFailure
		return item, row.Scan(&item.ID, &item.Kind, &item.ResourceType, &item.ResourceID, &item.Name, &item.ProjectID, &item.At)
	})
	if err != nil {
		return page, fmt.Errorf("read what failed: %w", err)
	}
	return page, tx.Commit(ctx)
}

// higher keeps the last one of two that are equal.
func higher(before *UsagePeak, now UsagePeak) *UsagePeak {
	if before != nil && before.Value > now.Value {
		return before
	}
	return &now
}
