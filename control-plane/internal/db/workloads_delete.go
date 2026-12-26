package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Two-phase delete (#293).
//
//	DeleteWorkload   status = deleting, every replica gets action=stop, routes leave the edge
//	agent + edge     confirm that the container and the route are gone
//	Purge…           removes the row
//
// The row stays visible until the last step, so the UI never says "gone" about something that
// still runs. A node that never answers turns the row into "orphaned", and then only an
// explicit ForceDeleteWorkload removes it.

// ErrWorkloadDeleting is returned by every mutation of an application that is being deleted.
var ErrWorkloadDeleting = errors.New("application is being deleted")

// ErrWorkloadNotOrphaned is returned when a forced delete is not justified yet.
var ErrWorkloadNotOrphaned = errors.New("only an orphaned application can be force-deleted; its node may still confirm the removal")

// WorkloadStatusOrphaned is computed when listing, never stored: it ends by itself when the
// node comes back and confirms.
const WorkloadStatusOrphaned = "orphaned"

// How long the purge waits for the proxy to confirm that a route is gone. Bounded, because an
// installation without a working edge must still be able to delete applications.
const edgeConfirmTimeout = 2 * time.Minute

// DeleteOrphanAfter is how long an offline node may keep a delete pending before the
// application is shown as orphaned (NORIX_DELETE_ORPHAN_AFTER, for example "10m").
func DeleteOrphanAfter() time.Duration {
	const fallback = 5 * time.Minute
	value, err := time.ParseDuration(strings.TrimSpace(os.Getenv("NORIX_DELETE_ORPHAN_AFTER")))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

// replicaPending is true while the container of replica wr may still exist. A replica without
// a node, or on a control plane that runs no containers, has nobody left to ask: it never blocks.
const replicaPending = `(wr.assigned_node_id IS NOT NULL
	AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.id = wr.assigned_node_id AND ` + idleLocalNode + `)
	AND (wr.desired_action = 'stop' OR wr.status NOT IN ('stopped', 'failed', 'pending')))`

// orphanedPredicate needs a workloads row aliased w and the timeout in seconds as argument n.
func orphanedPredicate(n int) string {
	return fmt.Sprintf(`(w.status = 'deleting' AND EXISTS (
		SELECT 1 FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
		WHERE wr.workload_id = w.id AND %[1]s
		  AND n.status = 'offline'
		  AND wr.updated_at < NOW() - make_interval(secs => $%[2]d)
		UNION ALL
		SELECT 1 FROM replica_leftovers l JOIN nodes n ON n.id = l.node_id
		WHERE l.workload_id = w.id
		  AND n.status = 'offline'
		  AND w.updated_at < NOW() - make_interval(secs => $%[2]d)))`, replicaPending, n)
}

// lockLiveWorkload locks the row for the rest of tx and fails if it is gone or being deleted,
// so a concurrent delete cannot be overwritten by a deploy, an edit or a build.
func lockLiveWorkload(ctx context.Context, tx pgx.Tx, workloadID string) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM workloads WHERE id = $1::uuid FOR UPDATE`, workloadID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("workload not found")
	}
	if err != nil {
		return err
	}
	if status == "deleting" {
		return ErrWorkloadDeleting
	}
	return nil
}

// lockReportedWorkloads locks the applications of the replicas that a node reports, always in the same
// order. Everything that changes an application locks it first and its replicas later: in another order,
// a report and a deploy can wait for each other, and PostgreSQL cancels one of them (#623).
func lockReportedWorkloads(ctx context.Context, tx pgx.Tx, reported []string) error {
	ids := make([]string, 0, len(reported))
	for _, id := range reported {
		var valid pgtype.UUID // labels on the node are free text
		if valid.Scan(id) == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `
		SELECT 1 FROM workloads
		WHERE id = ANY($1::uuid[]) OR id IN (SELECT workload_id FROM workload_replicas WHERE id = ANY($1::uuid[]))
		ORDER BY id FOR NO KEY UPDATE`, ids)
	if err != nil {
		return fmt.Errorf("lock reported workloads: %w", err)
	}
	return nil
}

// DeleteWorkload starts the delete. It is idempotent: a second call does not raise the
// generation, which would invalidate an ack already on its way.
func DeleteWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := lockLiveWorkload(ctx, tx, workloadID); errors.Is(err, ErrWorkloadDeleting) {
		return nil
	} else if err != nil {
		return err
	}
	if err := markWorkloadDeleting(ctx, tx, tenantID, workloadID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, tenantID, "workload.deleting", "workload", workloadID, actor, nil); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_, _ = PurgeDeletingWorkloads(ctx, pool, tenantID)
	return nil
}

// markWorkloadDeleting is the first phase. Every path that deletes an application must use it:
// setting only workloads.status leaves the replicas running.
func markWorkloadDeleting(ctx context.Context, tx pgx.Tx, tenantID, workloadID string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE workloads SET
			status = 'deleting',
			desired_action = 'stop',
			desired_generation = desired_generation + 1,
			volume_pending_op = NULL,
			updated_at = NOW()
		WHERE id = $1::uuid`, workloadID); err != nil {
		return fmt.Errorf("mark workload deleting: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE workload_replicas SET
			desired_action = 'stop',
			desired_generation = desired_generation + 1,
			status = 'deleting',
			updated_at = NOW()
		WHERE workload_id = $1::uuid`, workloadID); err != nil {
		return fmt.Errorf("mark replicas deleting: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE domain_routes SET status = 'deleting', updated_at = NOW(),
			edge_generation = COALESCE((SELECT MAX(generation) FROM edge_snapshots WHERE organization_id = $2::uuid), 0) + 1
		WHERE workload_id = $1::uuid`, workloadID, tenantID)
	if err != nil {
		return fmt.Errorf("mark routes deleting: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO edge_snapshots (organization_id, generation, status, message)
		SELECT $1::uuid, COALESCE(MAX(generation), 0) + 1, 'pending', 'application deleted'
		FROM edge_snapshots WHERE organization_id = $1::uuid`, tenantID); err != nil {
		return fmt.Errorf("bump edge generation: %w", err)
	}
	return nil
}

// PurgeDeletingWorkloads is the last phase: it removes the applications whose containers and
// routes are confirmed gone.
func PurgeDeletingWorkloads(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM workloads w
		WHERE w.status = 'deleting'
		  AND w.organization_id = $1::uuid
		  AND NOT EXISTS (SELECT 1 FROM workload_replicas wr WHERE wr.workload_id = w.id AND `+replicaPending+`)
		  AND NOT EXISTS (SELECT 1 FROM replica_leftovers l WHERE l.workload_id = w.id)
		  AND NOT EXISTS (
			SELECT 1 FROM domain_routes d
			WHERE d.workload_id = w.id AND d.updated_at > NOW() - make_interval(secs => $2)
		  )`, tenantID, edgeConfirmTimeout.Seconds())
	if err != nil {
		return 0, fmt.Errorf("purge workloads: %w", err)
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

// PurgeAllDeletingWorkloads purges every organization. One that fails does not stop the rest.
func PurgeAllDeletingWorkloads(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	orgs, err := ListOrganizationIDs(ctx, pool)
	if err != nil {
		return 0, err
	}
	var total int64
	var failed []error
	for _, orgID := range orgs {
		n, err := PurgeDeletingWorkloads(ctx, pool, orgID)
		if err != nil {
			failed = append(failed, err)
		}
		total += n
	}
	return total, errors.Join(failed...)
}

// ForceDeleteWorkload removes an orphaned application without the confirmation of its node.
// The container may still run there; the audit log keeps where, so it can be cleaned up.
func ForceDeleteWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	var orphaned bool
	var left string
	err = tx.QueryRow(ctx, `
		SELECT `+orphanedPredicate(2)+`, COALESCE((
			SELECT string_agg(place, ', ') FROM (
				SELECT n.name || ':' || COALESCE(NULLIF(wr.container_id, ''), 'unknown') AS place
				FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
				WHERE wr.workload_id = w.id AND `+replicaPending+`
				UNION ALL
				SELECT n.name || ':unknown' FROM replica_leftovers l JOIN nodes n ON n.id = l.node_id
				WHERE l.workload_id = w.id) places), '')
		FROM workloads w WHERE w.id = $1::uuid FOR UPDATE OF w`,
		workloadID, DeleteOrphanAfter().Seconds()).Scan(&orphaned, &left)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("workload not found")
	}
	if err != nil {
		return fmt.Errorf("check orphaned workload: %w", err)
	}
	if !orphaned {
		return ErrWorkloadNotOrphaned
	}
	if _, err := tx.Exec(ctx, `DELETE FROM workloads WHERE id = $1::uuid`, workloadID); err != nil {
		return fmt.Errorf("force delete workload: %w", err)
	}
	if err := writeAudit(ctx, tx, tenantID, "workload.force_deleted", "workload", workloadID, actor, map[string]string{
		"unconfirmed_containers": left,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
