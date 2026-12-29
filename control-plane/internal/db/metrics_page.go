package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MetricRetention is how long the samples of the nodes stay. The page of the metrics shows one hour.
const MetricRetention = 2 * time.Hour

// MetricPoint is what a node used during one minute.
type MetricPoint struct {
	At           int64   `json:"at"`
	CPU          float64 `json:"cpu"`
	MemoryFreeMB float64 `json:"memory_free_mb"`
}

// NodeMetrics is a node with its last hour. A minute without samples has no point: the node did not report.
type NodeMetrics struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Status        string        `json:"status"`
	CPU           float64       `json:"cpu"`
	MemoryTotalMB int64         `json:"memory_total_mb"`
	MemoryFreeMB  int64         `json:"memory_free_mb"`
	DiskFreeMB    int64         `json:"disk_free_mb"`
	DiskTotalMB   int64         `json:"disk_total_mb"` // 0: its agent does not say it
	DiskAlert     string        `json:"disk_alert"`    // low or critical
	Points        []MetricPoint `json:"points"`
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
	Nodes    []NodeMetrics   `json:"nodes"`
	Failures []RecentFailure `json:"failures"`
}

func GetMetricsPage(ctx context.Context, pool *pgxpool.Pool, organizationID string) (MetricsPage, error) {
	page := MetricsPage{Nodes: []NodeMetrics{}, Failures: []RecentFailure{}}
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
		       COALESCE(memory_free_mb, 0)::bigint, COALESCE(disk_free_mb, 0)::bigint, disk_total_mb, disk_alert
		FROM nodes WHERE organization_id = $1::uuid ORDER BY name, id`, organizationID)
	if err != nil {
		return page, fmt.Errorf("list the nodes of the metrics: %w", err)
	}
	page.Nodes, err = pgx.AppendRows(page.Nodes, rows, func(row pgx.CollectableRow) (NodeMetrics, error) {
		node := NodeMetrics{Points: []MetricPoint{}}
		return node, row.Scan(&node.ID, &node.Name, &node.Status, &node.CPU, &node.MemoryTotalMB, &node.MemoryFreeMB, &node.DiskFreeMB, &node.DiskTotalMB, &node.DiskAlert)
	})
	if err != nil {
		return page, fmt.Errorf("read the nodes of the metrics: %w", err)
	}
	byID := make(map[string]*NodeMetrics, len(page.Nodes))
	for i := range page.Nodes {
		byID[page.Nodes[i].ID] = &page.Nodes[i]
	}

	rows, err = tx.Query(ctx, `
		SELECT node_id::text, EXTRACT(EPOCH FROM date_trunc('minute', ts))::bigint AS at,
		       AVG(value) FILTER (WHERE name = 'node_cpu_usage_percent') AS cpu,
		       AVG(value) FILTER (WHERE name = 'node_memory_free_mb') AS memory
		FROM metric_samples
		WHERE organization_id = $1::uuid AND node_id IS NOT NULL AND ts > NOW() - INTERVAL '1 hour'
		  AND name IN ('node_cpu_usage_percent', 'node_memory_free_mb')
		GROUP BY 1, 2 ORDER BY 2`, organizationID)
	if err != nil {
		return page, fmt.Errorf("list the samples: %w", err)
	}
	var nodeID string
	var at int64
	var cpu, memory *float64
	if _, err := pgx.ForEachRow(rows, []any{&nodeID, &at, &cpu, &memory}, func() error {
		if node := byID[nodeID]; node != nil && cpu != nil && memory != nil {
			node.Points = append(node.Points, MetricPoint{At: at, CPU: *cpu, MemoryFreeMB: *memory})
		}
		return nil
	}); err != nil {
		return page, fmt.Errorf("read the samples: %w", err)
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
