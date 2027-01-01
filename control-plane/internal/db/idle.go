package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of the time without visits, in seconds.
const (
	MinIdleSeconds = 60
	MaxIdleSeconds = 24 * 60 * 60
)

// ObservedIdle is what the agent says about an app that stops without visits (#357).
type ObservedIdle struct {
	State       string `json:"state"`
	Since       int64  `json:"since"`
	LastVisitAt int64  `json:"last_visit_at"`
	WakesToday  int32  `json:"wakes_today"`
	LastWakeMs  int64  `json:"last_wake_ms"`
	Error       string `json:"error"`
	// Told: the owner knows that it does not wake up. Each visit tries again, and that is not news.
	Told bool `json:"told,omitempty"`
}

// WorkloadIdle is the option of an app and what it does now.
type WorkloadIdle struct {
	ObservedIdle
	Seconds int32
	Blocked string
}

// ErrIdle explains why an app cannot stop without visits.
var ErrIdle = errors.New("this app cannot stop without visits")

// IdleBlockedError has the reason as a code, for the panel, and its message in words.
type IdleBlockedError struct{ Code string }

func (e *IdleBlockedError) Unwrap() error { return ErrIdle }

func (e *IdleBlockedError) Error() string {
	return ErrIdle.Error() + ": " + map[string]string{
		"compose":  "it is part of a Compose file, and its services need each other",
		"runtime":  "only an app in a container can",
		"volume":   "it keeps files in a volume",
		"replicas": "it has more than one replica",
		"node":     "its node has an older version of Norix; update its agent",
	}[e.Code]
}

// idleBlockedSQL needs the app as w and its node, which can be missing, as n.
const idleBlockedSQL = `CASE
	WHEN w.stack_id IS NOT NULL OR w.compose_service <> '' OR w.runtime = 'docker-compose' THEN 'compose'
	WHEN w.runtime NOT IN ('', 'container', 'static-site') THEN 'runtime'
	WHEN jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) > 0 THEN 'volume'
	WHEN w.replica_count > 1 THEN 'replicas'
	WHEN n.id IS NOT NULL AND NOT n.idle_apps THEN 'node'
	ELSE '' END`

// shownStatusSQL is the status of an app, as w, for a list: one that sleeps without visits does not run, and it is
// not a problem. "not_waking" is.
const shownStatusSQL = `CASE WHEN w.status <> 'running' THEN w.status
	WHEN w.idle->>'state' IN ('asleep', 'waking') THEN w.idle->>'state'
	WHEN w.idle->>'state' = 'failed' THEN 'not_waking' ELSE w.status END`

// ListWorkloadIdle returns the option of each app of a project, by its id.
func ListWorkloadIdle(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (map[string]WorkloadIdle, error) {
	out := map[string]WorkloadIdle{}
	return out, withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT w.id::text, w.idle_seconds, `+idleBlockedSQL+`, w.idle::text
			FROM workloads w LEFT JOIN nodes n ON n.id = w.assigned_node_id
			WHERE w.project_id = $1::uuid`, projectID)
		if err != nil {
			return err
		}
		var id, blocked, observed string
		var seconds int32
		_, err = pgx.ForEachRow(rows, []any{&id, &seconds, &blocked, &observed}, func() error {
			item := WorkloadIdle{Seconds: seconds, Blocked: blocked}
			out[id] = item
			if seconds == 0 {
				return nil
			}
			err := json.Unmarshal([]byte(observed), &item.ObservedIdle)
			out[id] = item
			return err
		})
		return err
	})
}

// SetWorkloadIdle saves the time without visits; 0 is always on. It says whether the app needs a deploy: only
// when it goes from one to the other, and it runs.
func SetWorkloadIdle(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, seconds int32, actor AuditActor) (deploy bool, err error) {
	return deploy, withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := lockLiveWorkload(ctx, tx, workloadID); err != nil {
			return err
		}
		var before int32
		var blocked, status string
		if err := tx.QueryRow(ctx, `
			SELECT w.idle_seconds, `+idleBlockedSQL+`, w.status
			FROM workloads w LEFT JOIN nodes n ON n.id = w.assigned_node_id WHERE w.id = $1::uuid`, workloadID).Scan(&before, &blocked, &status); err != nil {
			return err
		}
		if seconds > 0 && blocked != "" {
			return &IdleBlockedError{Code: blocked}
		}
		deploy = (before > 0) != (seconds > 0) && (status == "running" || status == "unready" || status == "deploying")
		if _, err := tx.Exec(ctx, `UPDATE workloads SET idle_seconds = $2, updated_at = NOW() WHERE id = $1::uuid`, workloadID, seconds); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "workload.idle_changed", "workload", workloadID, actor, map[string]string{"seconds": fmt.Sprint(seconds)})
	})
}

// WakeWorkload asks the node to wake the app, as a visit does.
func WakeWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := lockLiveWorkload(ctx, tx, workloadID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE workloads SET wake_order = wake_order + 1 WHERE id = $1::uuid`, workloadID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "workload.woken", "workload", workloadID, actor, nil)
	})
}

// idleAllows refuses a change that an app which stops without visits cannot have.
func idleAllows(ctx context.Context, tx pgx.Tx, workload Workload) error {
	var on bool
	if err := tx.QueryRow(ctx, `SELECT idle_seconds > 0 FROM workloads WHERE id = $1::uuid`, workload.ID).Scan(&on); err != nil || !on {
		return err
	}
	switch {
	case len(workload.VolumeMounts) > 0:
		return &IdleBlockedError{Code: "volume"}
	case workload.ReplicaCount > 1:
		return &IdleBlockedError{Code: "replicas"}
	}
	return nil
}

// saveObservedIdle keeps what the node said. When the app stops waking up, it tells the owner once.
func saveObservedIdle(ctx context.Context, tx pgx.Tx, tenantID, workloadID string, observed *ObservedIdle) error {
	var raw, projectID, project, name string
	if err := tx.QueryRow(ctx, `
		SELECT w.idle::text, p.id::text, p.name, w.name FROM workloads w JOIN projects p ON p.id = w.project_id WHERE w.id = $1::uuid`,
		workloadID).Scan(&raw, &projectID, &project, &name); err != nil {
		return err
	}
	if observed == nil {
		if raw == "{}" {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE workloads SET idle = '{}'::jsonb WHERE id = $1::uuid`, workloadID)
		return err
	}
	var before ObservedIdle
	if err := json.Unmarshal([]byte(raw), &before); err != nil {
		return err
	}
	now := *observed
	if !slices.Contains([]string{"awake", "asleep", "waking", "failed"}, now.State) {
		now.State = ""
	}
	// PostgreSQL reads it as a date, and a wrong one would break the home page.
	now.Since = min(max(now.Since, 0), time.Now().Unix())
	now.Error = truncate(now.Error, 500)
	now.Told = now.State == "failed" || before.Told && now.State == "waking"
	if now == before {
		return nil
	}
	encoded, err := json.Marshal(now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE workloads SET idle = $2::jsonb WHERE id = $1::uuid`, workloadID, string(encoded)); err != nil {
		return err
	}
	if !now.Told || before.Told {
		return nil
	}
	return EnqueueNotification(ctx, tx, tenantID, projectID, "wake.failed", fmt.Sprintf("wake.failed:%s:%d", workloadID, now.Since), map[string]string{
		"event": "wake.failed", "project_id": projectID, "project_name": project, "workload_id": workloadID, "workload_name": name,
		"message": now.Error,
	})
}
