package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const auditPage = 50

// AuditPageEvent is an event with the names that a person knows.
type AuditPageEvent struct {
	ID                                                                    int64
	At                                                                    time.Time
	ActorEmail, ActorName, Action, ResourceType, ResourceID, ResourceName string
}

// ListAuditPage returns the last events before one of them, newest first. 0: the last ones.
func ListAuditPage(ctx context.Context, pool *pgxpool.Pool, tenantID string, before int64) (events []AuditPageEvent, more bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT e.id, e.created_at, COALESCE(e.actor_email, ''), COALESCE(u.name, ''), e.action, e.resource_type, COALESCE(e.resource_id, ''),
			       COALESCE(NULLIF(e.metadata->>'name', ''), NULLIF(e.metadata->>'hostname', ''), NULLIF(e.metadata->>'email', ''), NULLIF(e.metadata->>'account', ''),
			         CASE e.resource_type
			           WHEN 'workload' THEN (SELECT name FROM workloads WHERE id = e.resource)
			           WHEN 'managed_database' THEN (SELECT name FROM managed_databases WHERE id = e.resource)
			           WHEN 'compose_stack' THEN (SELECT name FROM compose_stacks WHERE id = e.resource)
			           WHEN 'job' THEN (SELECT name FROM scheduled_jobs WHERE id = e.resource)
			           WHEN 'node' THEN (SELECT name FROM nodes WHERE id = e.resource)
			           WHEN 'project' THEN (SELECT name FROM projects WHERE id = e.resource)
			           WHEN 'sandbox' THEN (SELECT name FROM sandboxes WHERE id = e.resource)
			           WHEN 'user' THEN (SELECT email FROM users WHERE id = e.resource)
			         END, '')
			FROM (
				SELECT *, CASE WHEN resource_id ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN resource_id::uuid END AS resource
				FROM audit_events
				WHERE organization_id = $1::uuid AND ($2 = 0 OR (created_at, id) < (SELECT created_at, id FROM audit_events WHERE id = $2 AND organization_id = $1::uuid))
				ORDER BY created_at DESC, id DESC LIMIT $3
			) e LEFT JOIN users u ON u.id = e.actor_user_id ORDER BY e.created_at DESC, e.id DESC`, tenantID, before, auditPage+1)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AuditPageEvent])
		return err
	})
	if len(events) > auditPage {
		events, more = events[:auditPage], true
	}
	return events, more, err
}
