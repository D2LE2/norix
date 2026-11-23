package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SetPreferredHostPort stores the operator-requested publish port (0 = auto).
func SetPreferredHostPort(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, preferred int32) error {
	if preferred < 0 {
		preferred = 0
	}
	if preferred > 0 && (preferred < HostPortMin || preferred > HostPortMax) {
		return fmt.Errorf("host port %d out of range (%d–%d)", preferred, HostPortMin, HostPortMax)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE workloads SET preferred_host_port = $2, updated_at = NOW()
		WHERE id = $1::uuid`, workloadID, preferred)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("workload not found")
	}
	return tx.Commit(ctx)
}
