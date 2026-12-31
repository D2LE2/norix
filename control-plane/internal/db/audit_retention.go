package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AuditDays is NORIX_AUDIT_RETENTION_DAYS: how long the audit log stays in the database (#448). 0, the default: for
// ever. Less than 30 days would be a mistake more often than a wish.
func AuditDays() int {
	days := envInt("NORIX_AUDIT_RETENTION_DAYS", 0, 0, 36500)
	if days > 0 {
		days = max(days, 30)
	}
	return days
}

// PruneAuditEvents deletes the old ones, and never one that a destination outside still waits for. The panel cannot
// do it for a person: its role only reads and adds.
func PruneAuditEvents(ctx context.Context, systemPool *pgxpool.Pool, days int) (deleted int64, err error) {
	if days <= 0 {
		return 0, nil
	}
	for {
		tag, err := systemPool.Exec(ctx, `
			DELETE FROM audit_events WHERE id IN (
				SELECT e.id FROM audit_events e WHERE e.created_at < $1 AND NOT EXISTS (
					SELECT 1 FROM audit_sinks s WHERE s.organization_id = e.organization_id
					  AND (e.position > s.cursor OR e.position IS NULL AND e.id > s.first_event))
				ORDER BY e.id LIMIT 10000)`, time.Now().AddDate(0, 0, -days))
		deleted += tag.RowsAffected()
		if err != nil || tag.RowsAffected() < 10000 {
			return deleted, err
		}
	}
}
