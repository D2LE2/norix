package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// usageNow is how old a measure can be and still be what an app uses now. The panel cuts the line of a graph
// after the same time.
const usageNow = 150 * time.Second

// ObservedUsage is what a node says about one of its containers, or about a service of a Compose app. It has one
// of the three ids.
type ObservedUsage struct {
	ReplicaID, DatabaseID         string
	StackID, Service              string
	CPUPercent                    float64
	MemoryBytes, MemoryLimitBytes int64
}

// UsagePoint is one minute. A minute without measures has no point.
type UsagePoint struct {
	At     int64   `json:"at"`
	CPU    float64 `json:"cpu"`
	Memory int64   `json:"memory"`
}

// UsagePeak is the highest measure, and when it was.
type UsagePeak struct {
	At    int64   `json:"at"`
	Value float64 `json:"value"`
}

// UsageNow is the last measure. The replica that uses most, which can be another one for each thing.
type UsageNow struct {
	CPU         float64 `json:"cpu"`
	CPUNode     string  `json:"cpu_node"`
	Memory      int64   `json:"memory"`
	MemoryLimit int64   `json:"memory_limit"` // 0: without a limit
	MemoryNode  string  `json:"memory_node"`
	NodeMemory  int64   `json:"node_memory"`
}

// UsageService is a service of a Compose app, with all its containers.
type UsageService struct {
	Name        string  `json:"name"`
	CPU         float64 `json:"cpu"`
	Memory      int64   `json:"memory"`
	MemoryLimit int64   `json:"memory_limit"` // 0: without a limit
}

// UsageNode is a node by its name.
type UsageNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UsageRoom is the node of the app with less memory that nobody reserved.
type UsageRoom struct {
	Node   string `json:"node"`
	FreeMB int64  `json:"free_mb"`
}

// Usage is the last hour of an app or of a database.
type Usage struct {
	Now        *UsageNow    `json:"now"` // null: there is no measure now
	Points     []UsagePoint `json:"points"`
	CPUPeak    *UsagePeak   `json:"cpu_peak"`
	MemoryPeak *UsagePeak   `json:"memory_peak"`
	// Old is a node whose agent does not measure yet.
	Old  *UsageNode `json:"old_node"`
	Room *UsageRoom `json:"room"`
	// Services has the last measure of each one, only for a Compose app.
	Services []UsageService `json:"services,omitempty"`
}

// ErrUsageNotFound is for an app or a database that is not of the organization.
var ErrUsageNotFound = errors.New("not found")

// RecordAppUsage saves the measures of a node in one write. It takes only the replicas and the databases that
// this node has now, the services that Norix knows, and one measure of each one.
func RecordAppUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, items []ObservedUsage) error {
	var replicas, databases, stacks []pgtype.UUID
	var services []string
	var cpu []float64
	var memory, limits []int64
	for _, item := range items {
		if math.IsNaN(item.CPUPercent) || item.CPUPercent < 0 || item.MemoryBytes < 0 || item.MemoryLimitBytes < 0 {
			continue
		}
		replica, database, stack := usageID(item.ReplicaID), usageID(item.DatabaseID), usageID(item.StackID)
		replicas, databases = append(replicas, replica), append(databases, database)
		stacks, services = append(stacks, stack), append(services, item.Service)
		cpu = append(cpu, min(item.CPUPercent, 100))
		memory, limits = append(memory, item.MemoryBytes), append(limits, item.MemoryLimitBytes)
	}
	if len(replicas) == 0 {
		return nil
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			WITH sent AS (
				SELECT * FROM unnest($3::uuid[], $4::uuid[], $5::real[], $6::bigint[], $7::bigint[], $8::uuid[], $9::text[]) AS s (replica, database, cpu, memory, memory_limit, stack, service)
				WHERE num_nonnulls(s.replica, s.database, s.stack) = 1
			)
			INSERT INTO usage_samples (organization_id, node_id, workload_id, database_id, stack_id, service, replica_index, cpu_percent, memory_bytes, memory_limit_bytes)
			(SELECT DISTINCT ON (r.id) $1::uuid, $2::uuid, r.workload_id, NULL::uuid, NULL::uuid, NULL::text, r.replica_index, s.cpu, s.memory, s.memory_limit
			 FROM sent s JOIN workload_replicas r ON r.id = s.replica
			 WHERE r.organization_id = $1::uuid AND r.assigned_node_id = $2::uuid
			 ORDER BY r.id, s.memory DESC)
			UNION ALL
			(SELECT DISTINCT ON (d.id) $1::uuid, $2::uuid, NULL::uuid, d.id, NULL::uuid, NULL::text, 0, s.cpu, s.memory, s.memory_limit
			 FROM sent s JOIN managed_databases d ON d.id = s.database
			 WHERE d.organization_id = $1::uuid AND d.node_id = $2::uuid
			 ORDER BY d.id, s.memory DESC)
			UNION ALL
			(SELECT DISTINCT ON (c.id, s.service) $1::uuid, $2::uuid, NULL::uuid, NULL::uuid, c.id, s.service, 0, s.cpu, s.memory, s.memory_limit
			 FROM sent s JOIN compose_stacks c ON c.id = s.stack
			 WHERE c.organization_id = $1::uuid AND c.assigned_node_id = $2::uuid AND c.services @> jsonb_build_array(jsonb_build_object('name', s.service))
			 ORDER BY c.id, s.service, s.memory DESC)`,
			tenantID, nodeID, replicas, databases, cpu, memory, limits, stacks, services)
		if err != nil {
			return fmt.Errorf("save the use of the apps: %w", err)
		}
		return nil
	})
}

// usageID is not valid when the text is not an id.
func usageID(text string) (id pgtype.UUID) {
	_ = id.Scan(text)
	return id
}

// RetainUsageSamples deletes the measures that are older than keep.
func RetainUsageSamples(ctx context.Context, pool *pgxpool.Pool, keep time.Duration) error {
	_, err := pool.Exec(ctx, `DELETE FROM usage_samples WHERE ts < NOW() - make_interval(secs => $1::double precision)`, keep.Seconds())
	return err
}

// GetAppUsage returns the last hour of an app. With several replicas, each minute is of the one that uses most.
func GetAppUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (Usage, error) {
	return getUsage(ctx, pool, tenantID, workloadID, "workload_id", `
		SELECT n.id::text, n.name, n.app_usage, `+freeMemorySQL+`
		FROM nodes n WHERE n.id IN (SELECT r.assigned_node_id FROM workload_replicas r WHERE r.workload_id = $1::uuid)
		ORDER BY 4, n.name`, `SELECT EXISTS (SELECT 1 FROM workloads WHERE id = $1::uuid)`)
}

// freeMemorySQL is what nobody reserved in the node n.
const freeMemorySQL = `n.memory_total_mb - ` + databaseMemorySQL + `
		       - COALESCE((SELECT SUM(w.memory_limit_mb) FROM workload_replicas o JOIN workloads w ON w.id = o.workload_id
		                   WHERE o.assigned_node_id = n.id
		                     AND (o.desired_action <> 'none' OR o.status IN ('running', 'deploying', 'unready', 'stopping'))), 0)
		       - COALESCE((SELECT SUM(s.memory_mb) FROM sandboxes s WHERE s.node_id = n.id AND s.state IN ('creating', 'running')), 0)`

// GetDatabaseUsage returns the last hour of a managed database.
func GetDatabaseUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, databaseID string) (Usage, error) {
	return getUsage(ctx, pool, tenantID, databaseID, "database_id", `
		SELECT n.id::text, n.name, n.app_usage, `+freeMemorySQL+`
		FROM nodes n WHERE n.id = (SELECT d.node_id FROM managed_databases d WHERE d.id = $1::uuid)`,
		`SELECT EXISTS (SELECT 1 FROM managed_databases WHERE id = $1::uuid)`)
}

// GetComposeUsage returns the last hour of a Compose app: in each moment, the sum of its services.
func GetComposeUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, stackID string) (Usage, error) {
	usage, err := getUsage(ctx, pool, tenantID, stackID, "stack_id", `
		SELECT n.id::text, n.name, n.app_usage, `+freeMemorySQL+`
		FROM nodes n WHERE n.id = (SELECT c.assigned_node_id FROM compose_stacks c WHERE c.id = $1::uuid)`,
		`SELECT EXISTS (SELECT 1 FROM compose_stacks WHERE id = $1::uuid)`)
	if err != nil || usage.Now == nil {
		return usage, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT service, cpu_percent::float8, memory_bytes, memory_limit_bytes FROM usage_samples
			WHERE stack_id = $1::uuid AND ts = (SELECT MAX(ts) FROM usage_samples WHERE stack_id = $1::uuid) ORDER BY service`, stackID)
		if err != nil {
			return err
		}
		usage.Services, err = pgx.CollectRows(rows, pgx.RowToStructByPos[UsageService])
		return err
	})
	return usage, err
}

// composeSamplesSQL has the samples of a Compose app as if it were one container.
const composeSamplesSQL = `(SELECT stack_id, node_id, 0 AS replica_index, LEAST(SUM(cpu_percent), 100)::real AS cpu_percent,
	LEAST(SUM(memory_bytes), 1::bigint << 60)::bigint AS memory_bytes, 0::bigint AS memory_limit_bytes, ts
	FROM usage_samples WHERE stack_id = $1::uuid GROUP BY stack_id, node_id, ts)`

// getUsage reads under the policies of the organization. column, nodes and exists are never of the request.
func getUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, id, column, nodes, exists string) (Usage, error) {
	usage, samples := Usage{Points: []UsagePoint{}}, "usage_samples"
	if column == "stack_id" {
		samples = composeSamplesSQL
	}
	if !usageID(id).Valid {
		return usage, ErrUsageNotFound
	}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var found bool
		if err := tx.QueryRow(ctx, exists, id).Scan(&found); err != nil {
			return err
		}
		if !found {
			return ErrUsageNotFound
		}

		rows, err := tx.Query(ctx, nodes, id)
		if err != nil {
			return err
		}
		var node UsageNode
		var measures bool
		var free int64
		if _, err := pgx.ForEachRow(rows, []any{&node.ID, &node.Name, &measures, &free}, func() error {
			if !measures && usage.Old == nil {
				usage.Old = &UsageNode{node.ID, node.Name}
			}
			if usage.Room == nil {
				usage.Room = &UsageRoom{Node: node.Name, FreeMB: max(0, free)}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("read the nodes of the use: %w", err)
		}

		rows, err = tx.Query(ctx, `
			SELECT at, MAX(cpu), MAX(memory)::bigint FROM (
				SELECT EXTRACT(EPOCH FROM date_trunc('minute', ts))::bigint AS at, AVG(cpu_percent) AS cpu, AVG(memory_bytes) AS memory
				FROM `+samples+` s WHERE `+column+` = $1::uuid AND ts > NOW() - INTERVAL '1 hour' GROUP BY 1, replica_index
			) each GROUP BY at ORDER BY at`, id)
		if err != nil {
			return err
		}
		if usage.Points, err = pgx.AppendRows(usage.Points, rows, pgx.RowToStructByPos[UsagePoint]); err != nil {
			return fmt.Errorf("read the use: %w", err)
		}
		for _, peak := range []struct {
			measure string
			to      **UsagePeak
		}{{"cpu_percent", &usage.CPUPeak}, {"memory_bytes", &usage.MemoryPeak}} {
			rows, err := tx.Query(ctx, `
				SELECT EXTRACT(EPOCH FROM ts)::bigint, `+peak.measure+`::float8 FROM `+samples+` s
				WHERE `+column+` = $1::uuid AND ts > NOW() - INTERVAL '1 hour' ORDER BY 2 DESC, 1 DESC LIMIT 1`, id)
			if err != nil {
				return err
			}
			found, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByPos[UsagePeak])
			if err != nil {
				return fmt.Errorf("read the highest use: %w", err)
			}
			if len(found) > 0 {
				*peak.to = found[0]
			}
		}

		rows, err = tx.Query(ctx, `
			SELECT DISTINCT ON (s.replica_index) s.cpu_percent::float8, n.name, s.memory_bytes, s.memory_limit_bytes, n.memory_total_mb
			FROM `+samples+` s JOIN nodes n ON n.id = s.node_id
			WHERE s.`+column+` = $1::uuid AND s.ts > NOW() - make_interval(secs => $2)
			ORDER BY s.replica_index, s.ts DESC`, id, usageNow.Seconds())
		if err != nil {
			return err
		}
		var one UsageNow
		var total int64
		_, err = pgx.ForEachRow(rows, []any{&one.CPU, &one.CPUNode, &one.Memory, &one.MemoryLimit, &total}, func() error {
			one.MemoryNode, one.NodeMemory = one.CPUNode, total<<20
			if usage.Now == nil {
				first := one
				usage.Now = &first
				return nil
			}
			if one.CPU > usage.Now.CPU {
				usage.Now.CPU, usage.Now.CPUNode = one.CPU, one.CPUNode
			}
			if one.full() > usage.Now.full() {
				usage.Now.Memory, usage.Now.MemoryLimit = one.Memory, one.MemoryLimit
				usage.Now.MemoryNode, usage.Now.NodeMemory = one.MemoryNode, one.NodeMemory
			}
			return nil
		})
		return err
	})
	return usage, err
}

// full is which part of its memory it uses: of its limit or, without one, of its node.
func (now UsageNow) full() float64 {
	most := now.MemoryLimit
	if most == 0 {
		most = now.NodeMemory
	}
	return float64(now.Memory) / float64(max(most, 1))
}
