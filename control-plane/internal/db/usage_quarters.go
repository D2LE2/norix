package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// quarterRetention is how long the page of the metrics can look back.
const quarterRetention = 7 * 24 * time.Hour

// binnedSamplesSQL groups the samples of the nodes, the apps and the databases from $1 to $2 in steps of $3. The peak is the
// real one, and not the highest average. A step without samples has no row.
const binnedSamplesSQL = `
	SELECT organization_id, kind, resource_id, replica_index, date_bin($3::interval, ts, 'epoch'::timestamptz) AS at,
	       COUNT(memory)::int AS samples, AVG(cpu)::real AS cpu_avg, MAX(cpu)::real AS cpu_max,
	       (array_agg(ts ORDER BY cpu DESC, ts DESC) FILTER (WHERE cpu IS NOT NULL))[1] AS cpu_max_at,
	       AVG(memory)::bigint AS memory_avg, MAX(memory) AS memory_max,
	       (array_agg(ts ORDER BY memory DESC, ts DESC) FILTER (WHERE memory IS NOT NULL))[1] AS memory_max_at,
	       (array_agg(memory_limit ORDER BY ts DESC))[1] AS memory_limit
	FROM (
		SELECT organization_id, CASE WHEN workload_id IS NULL THEN 'database' ELSE 'app' END AS kind, COALESCE(workload_id, database_id) AS resource_id, replica_index, cpu_percent AS cpu,
		       memory_bytes AS memory, memory_limit_bytes AS memory_limit, ts
		FROM usage_samples WHERE stack_id IS NULL AND ts >= $1 AND ts < $2
		UNION ALL
		SELECT organization_id, 'compose', stack_id, 0, LEAST(SUM(cpu_percent), 100)::real, LEAST(SUM(memory_bytes), 1::bigint << 60)::bigint, 0, ts
		FROM usage_samples WHERE stack_id IS NOT NULL AND ts >= $1 AND ts < $2 GROUP BY organization_id, stack_id, ts
		UNION ALL
		-- A node sends each thing in its own row, and the memory that is free. A number that does not fit would stop
		-- the summary of every organization.
		SELECT m.organization_id, 'node', m.node_id, 0, CASE WHEN m.name = 'node_cpu_usage_percent' THEN ROUND(LEAST(GREATEST(m.value, 0), 100)::numeric, 3)::real END,
		       CASE WHEN m.name = 'node_memory_free_mb' THEN (n.memory_total_mb - LEAST(GREATEST(m.value, 0), n.memory_total_mb)::bigint) << 20 END,
		       n.memory_total_mb::bigint << 20, m.ts
		FROM metric_samples m JOIN nodes n ON n.id = m.node_id
		WHERE m.ts >= $1 AND m.ts < $2 AND m.name IN ('node_cpu_usage_percent', 'node_memory_free_mb')
	) sample
	GROUP BY 1, 2, 3, 4, 5
	HAVING COUNT(cpu) > 0 AND COUNT(memory) > 0`

// SaveUsageQuarters summarizes the quarters of an hour that ended since the last time, and deletes the ones that
// are too old. Doing it again changes nothing. It goes before the samples are deleted.
func SaveUsageQuarters(ctx context.Context, pool *pgxpool.Pool) error {
	var from, to time.Time
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT MAX(at) FROM usage_quarters) + INTERVAL '15 minutes', 'epoch'), date_bin('15 minutes', NOW(), 'epoch')`).Scan(&from, &to); err != nil {
		return fmt.Errorf("look for the last quarter: %w", err)
	}
	if !from.Before(to) {
		return nil
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO usage_quarters (organization_id, kind, resource_id, replica_index, at, samples, cpu_avg, cpu_max, cpu_max_at, memory_avg, memory_max, memory_max_at, memory_limit)
		`+binnedSamplesSQL+` ON CONFLICT DO NOTHING`, from, to, 15*time.Minute); err != nil {
		return fmt.Errorf("summarize a quarter: %w", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM usage_quarters WHERE at < NOW() - make_interval(secs => $1::double precision)`, quarterRetention.Seconds()); err != nil {
		return fmt.Errorf("delete the old quarters: %w", err)
	}
	return nil
}

// MetricsPeriod is what the page of the metrics can show.
type MetricsPeriod struct {
	Name string
	long time.Duration
	step time.Duration // of each point
}

var metricsPeriods = []MetricsPeriod{
	{"hour", time.Hour, time.Minute},
	{"day", 24 * time.Hour, 15 * time.Minute},
	{"week", quarterRetention, time.Hour},
}

// ParseMetricsPeriod takes the last hour for a name that it does not know.
func ParseMetricsPeriod(name string) MetricsPeriod {
	for _, period := range metricsPeriods {
		if period.Name == name {
			return period
		}
	}
	return metricsPeriods[0]
}

// usageStepsSQL is what the page reads: the quarters that are saved, and the samples of the one that has not ended.
const usageStepsSQL = `
	WITH quarters AS (
		SELECT organization_id, kind, resource_id, replica_index, at, samples, cpu_avg, cpu_max, cpu_max_at, memory_avg, memory_max, memory_max_at, memory_limit
		FROM usage_quarters WHERE at >= $4
		UNION ALL ` + binnedSamplesSQL + `
	), steps AS (
		SELECT kind, resource_id, replica_index, date_bin($5::interval, at, 'epoch'::timestamptz) AS at,
		       SUM(cpu_avg * samples) / SUM(samples) AS cpu_avg, MAX(cpu_max)::float8 AS cpu_max,
		       (array_agg(cpu_max_at ORDER BY cpu_max DESC, at DESC))[1] AS cpu_max_at,
		       SUM(memory_avg::float8 * samples) / SUM(samples) AS memory_avg, MAX(memory_max) AS memory_max,
		       (array_agg(memory_max_at ORDER BY memory_max DESC, at DESC))[1] AS memory_max_at,
		       (array_agg(memory_limit ORDER BY at DESC))[1] AS memory_limit
		FROM quarters GROUP BY 1, 2, 3, 4
	)`

// usageSteps starts a query with the steps of a period, under the policies of the organization of tx.
func usageSteps(ctx context.Context, tx pgx.Tx, period MetricsPeriod, query string) (pgx.Rows, error) {
	var now, saved time.Time
	if err := tx.QueryRow(ctx, `SELECT NOW(), COALESCE((SELECT MAX(at) FROM usage_quarters) + INTERVAL '15 minutes', 'epoch')`).Scan(&now, &saved); err != nil {
		return nil, err
	}
	since := now.Add(-period.long)
	// The last hour is all from the samples: the quarters would hide the minutes.
	quarters, samples, step := since, saved, 15*time.Minute
	if period.step == time.Minute {
		quarters, samples, step = now.Add(time.Hour), since, period.step
	}
	if samples.Before(since) {
		samples = since
	}
	return tx.Query(ctx, usageStepsSQL+query, samples, now.Add(time.Minute), step, quarters, period.step)
}
