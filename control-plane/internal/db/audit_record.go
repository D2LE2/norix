package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RecordAudit writes a single audit row in its own transaction.
func RecordAudit(ctx context.Context, pool *pgxpool.Pool, organizationID, action, resourceType, resourceID string, actor AuditActor, metadata map[string]string) error {
	if pool == nil {
		return fmt.Errorf("database not configured")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin audit tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, organizationID, action, resourceType, resourceID, actor, metadata); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit audit: %w", err)
	}
	return nil
}
