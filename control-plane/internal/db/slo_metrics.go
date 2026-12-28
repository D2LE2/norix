package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SLOMetrics are the numbers of an organization that docs/runbooks/SLO.md uses (#480).
type SLOMetrics struct {
	NodesOnline, NodesOffline int
	// Deployments that ended, by how long ago they were created.
	Deployed, Failed map[string]int
	// Seconds since the last good backup of the panel, or -1 without any.
	PanelBackupAge float64
}

// SLOWindows are the times that the alerts look at.
var SLOWindows = []string{"1h", "6h"}

func GetSLOMetrics(ctx context.Context, pool *pgxpool.Pool, tenantID string) (SLOMetrics, error) {
	out := SLOMetrics{Deployed: map[string]int{}, Failed: map[string]int{}}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE status = 'online'), COUNT(*) FILTER (WHERE status <> 'online')
			FROM nodes WHERE NOT is_local AND token_revoked_at IS NULL`).Scan(&out.NodesOnline, &out.NodesOffline); err != nil {
			return fmt.Errorf("nodes: %w", err)
		}
		for _, window := range SLOWindows {
			var deployed, failed int
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*) FILTER (WHERE status IN ('running', 'unready', 'stopped')), COUNT(*) FILTER (WHERE status = 'failed')
				FROM deployments WHERE created_at > NOW() - $1::interval`, window).Scan(&deployed, &failed); err != nil {
				return fmt.Errorf("deployments: %w", err)
			}
			out.Deployed[window], out.Failed[window] = deployed, failed
		}
		return tx.QueryRow(ctx, `
			SELECT COALESCE(EXTRACT(EPOCH FROM NOW() - MAX(created_at)), -1)::float8
			FROM backups WHERE status IN ('completed', 'restored')`).Scan(&out.PanelBackupAge)
	})
	return out, err
}
