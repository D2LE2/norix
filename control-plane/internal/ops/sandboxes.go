package ops

import (
	"context"
	"log/slog"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/jackc/pgx/v5/pgxpool"
)

func startSandboxGC(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for tick := 0; ; tick++ {
		orgs, err := db.ListOrganizationIDs(ctx, pool)
		if err == nil {
			for _, orgID := range orgs {
				count, gcErr := db.GCExpiredSandboxes(ctx, pool, orgID)
				if gcErr != nil {
					logger.Warn("sandbox gc", "org", orgID, "error", gcErr)
				} else if count > 0 {
					logger.Info("expired sandboxes", "org", orgID, "count", count)
				}
				if _, err := db.EndOldSnapshots(ctx, pool, orgID); err != nil {
					logger.Warn("copies of sandboxes", "org", orgID, "error", err)
				}
				if err := db.CleanSandboxStore(ctx, pool, orgID); err != nil {
					logger.Warn("copies of sandboxes outside", "org", orgID, "error", err)
				}
				if _, err := db.StopIdleSandboxes(ctx, pool, orgID); err != nil {
					logger.Warn("idle sandboxes", "org", orgID, "error", err)
				}
				moved, err := db.MoveLostSandboxes(ctx, pool, orgID, sandboxhub.Default.Nodes())
				if err != nil {
					logger.Warn("sandboxes of a lost node", "org", orgID, "error", err)
				}
				for _, item := range moved {
					logger.Warn("a sandbox starts again in another node, without its files", "sandbox", item.Name, "node", item.NodeName)
				}
				// Their nodes get them with their next list.
				if _, err := db.FillSandboxPools(ctx, pool, orgID, sandboxhub.Default.Nodes()); err != nil {
					logger.Warn("the sandboxes that are kept ready", "org", orgID, "error", err)
				}
				if err := db.ForgetLostModelCalls(ctx, pool, orgID); err != nil {
					logger.Warn("requests to models that did not end", "org", orgID, "error", err)
				}
				if tick%120 == 0 { // Each hour.
					if err := db.ForgetOldRecordings(ctx, pool, orgID); err != nil {
						logger.Warn("old recordings of sandboxes", "org", orgID, "error", err)
					}
					if err := db.ForgetOldSandboxActivity(ctx, pool, orgID); err != nil {
						logger.Warn("old activity of sandboxes", "org", orgID, "error", err)
					}
				}
				if count > 0 || tick%20 == 0 { // Each search starts a process: not every 30 seconds.
					if _, err := db.RemoveSandboxLeftovers(ctx, pool, orgID); err != nil {
						logger.Warn("sandbox containers", "org", orgID, "error", err)
					}
				}
				if removed, err := db.RemoveSandboxesOverDisk(ctx, pool, orgID); err != nil {
					logger.Warn("sandbox disk use", "org", orgID, "error", err)
				} else if len(removed) > 0 {
					logger.Warn("removed sandboxes that wrote more than NORIX_SANDBOX_DISK_MB", "org", orgID, "names", removed)
				}
				previews, previewErr := db.GCExpiredPRPreviews(ctx, pool, orgID)
				if previewErr != nil {
					logger.Warn("preview gc", "org", orgID, "error", previewErr)
				} else if previews > 0 {
					logger.Info("expired pr previews", "org", orgID, "count", previews)
				}
				if warmErr := db.EnsureSandboxWarmPool(ctx, pool, orgID); warmErr != nil {
					logger.Warn("sandbox warm pool", "org", orgID, "error", warmErr)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
