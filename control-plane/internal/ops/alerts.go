package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/D2LE2/norix/control-plane/internal/notify"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errMissingTarget = errors.New("notification target is missing")

func Start(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	go startSandboxGC(ctx, pool, logger)
	// Telemetry is started separately from main via StartTelemetry.
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	runOnce(ctx, pool, logger)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce(ctx, pool, logger)
		}
	}
}

func runOnce(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) {
	pruned, err := db.PruneStoredLogs(ctx, pool, db.LoadLogRetention())
	if err != nil {
		logger.Warn("log prune failed", "error", err)
	} else if pruned.Total() > 0 {
		logger.Info("pruned stored logs", "workload", pruned.Workload, "build", pruned.Build, "segments", pruned.Segments)
	}
	if deleted, err := db.PruneAuditEvents(ctx, pool, db.AuditDays()); err != nil {
		logger.Warn("old events of the audit log", "error", err)
	} else if deleted > 0 {
		logger.Info("deleted old events of the audit log", "count", deleted)
	}
	// First the summary: nobody can make it without the samples.
	if err := db.SaveUsageQuarters(ctx, pool); err != nil {
		logger.Warn("the use of the last quarter of an hour", "error", err)
	} else {
		_ = db.RetainMetricSamples(ctx, pool, db.MetricRetention)
		_ = db.RetainUsageSamples(ctx, pool, db.MetricRetention)
	}

	orgs, err := db.ListOrganizationIDs(ctx, pool)
	if err != nil {
		logger.Warn("ops list orgs", "error", err)
		return
	}
	for _, orgID := range orgs {
		failed, err := listNewlyFailedDeployments(ctx, pool, orgID)
		if err != nil {
			logger.Warn("list failed deploys", "org", orgID, "error", err)
			continue
		}
		for _, workloadID := range failed {
			exists, _ := db.HasRecentAlert(ctx, pool, orgID, "deploy.failed", "workload", workloadID, 10*time.Minute)
			if exists {
				continue
			}
			msg := "workload deploy failed"
			_ = db.InsertAlert(ctx, pool, orgID, "deploy.failed", "warning", msg, "workload", workloadID)
			deliverWebhook(ctx, map[string]any{
				"kind": "deploy.failed", "organization_id": orgID, "workload_id": workloadID, "message": msg,
			})
		}
		if err := db.StartScheduledBackups(ctx, pool, orgID); err != nil {
			logger.Warn("start scheduled backups", "org", orgID, "error", err)
		}
		if err := db.DeleteRemoteBackups(ctx, pool, orgID); err != nil {
			logger.Warn("delete old backups", "org", orgID, "error", err)
		}
		if err := db.FollowPromotedDatabases(ctx, pool, orgID); err != nil {
			logger.Warn("apps of a promoted database", "org", orgID, "error", err)
		}
		if err := db.AlertLateReplicas(ctx, pool, orgID); err != nil {
			logger.Warn("late replicas", "org", orgID, "error", err)
		}
		if err := db.RunVolumeBackups(ctx, pool, orgID); err != nil {
			logger.Warn("volume backups", "org", orgID, "error", err)
		}
		if err := db.EnqueueRecentDeployEvents(ctx, pool, orgID); err != nil {
			logger.Warn("enqueue deploy notifications", "org", orgID, "error", err)
		}
		if err := deliverProjectNotifications(ctx, pool, orgID, logger); err != nil {
			logger.Warn("deliver notifications", "org", orgID, "error", err)
		}
	}
}

func deliverProjectNotifications(ctx context.Context, pool *pgxpool.Pool, orgID string, logger *slog.Logger) error {
	// With many, more than once. A receiver that does not answer cannot stop the rest of the work for long.
	for start := time.Now(); time.Since(start) < 10*time.Second; {
		count, err := deliverSome(ctx, pool, orgID, logger)
		if err != nil || count < notificationsAtOnce {
			return err
		}
	}
	return nil
}

const notificationsAtOnce = 20

func deliverSome(ctx context.Context, pool *pgxpool.Pool, orgID string, logger *slog.Logger) (int, error) {
	due, err := db.ClaimDueNotifications(ctx, pool, orgID, notificationsAtOnce)
	if err != nil {
		return 0, err
	}
	policy := gitssrf.PolicyFromEnv()
	for _, item := range due {
		var sendErr error
		if item.Target == "" {
			sendErr = errMissingTarget
		} else {
			sendErr = notify.Deliver(ctx, item.Kind, item.Target, item.Payload, policy)
		}
		if sendErr != nil {
			logger.Warn("notification delivery", "org", orgID, "id", item.ID, "kind", item.Kind, "error", sendErr)
		}
		if err := db.CompleteNotification(ctx, pool, orgID, item.ID, item.Attempts, sendErr); err != nil {
			logger.Warn("notification complete", "org", orgID, "id", item.ID, "error", err)
		}
	}
	return len(due), nil
}

// MarkStaleNodes sets offline the nodes of every organization that stopped reporting, and tells about it.
func MarkStaleNodes(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (int, error) {
	orgs, err := db.ListOrganizationIDs(ctx, pool)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, orgID := range orgs {
		marked, err := db.MarkStaleNodes(ctx, pool, orgID)
		if err != nil {
			logger.Warn("mark stale nodes", "org", orgID, "error", err)
			continue
		}
		total += len(marked)
		for _, node := range marked {
			// In the background: a slow receiver must not delay the move of the applications.
			go deliverWebhook(ctx, map[string]any{
				"kind": "node.down", "organization_id": orgID, "node_id": node.ID, "node_name": node.Name, "message": db.NodeDownMessage,
			})
		}
	}
	return total, nil
}

func listNewlyFailedDeployments(ctx context.Context, pool *pgxpool.Pool, orgID string) ([]string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := db.WithTenant(ctx, tx, orgID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text FROM workloads
		WHERE status = 'failed' AND updated_at > NOW() - INTERVAL '30 seconds'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func deliverWebhook(ctx context.Context, payload map[string]any) {
	url := strings.TrimSpace(os.Getenv("NORIX_ALERT_WEBHOOK_URL"))
	if url == "" {
		return
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}
