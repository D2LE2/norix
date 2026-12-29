package db

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// diskMargin is how much the free space has to grow over a limit to end the alert. A disk that goes up and
// down next to the limit gives one message (#732).
const diskMargin = 5

// DiskLimits are the percentages of free space: below low there is a warning, and below critical an urgent one.
func DiskLimits() (low, critical int32) {
	read := func(name string, usual int32) int32 {
		if value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && value >= 0 && value <= 90 {
			return int32(value)
		}
		return usual
	}
	low = read("NORIX_DISK_LOW_PERCENT", 15)
	return low, min(low, read("NORIX_DISK_CRITICAL_PERCENT", 5))
}

func nextDiskAlert(current string, freeMB, totalMB int64) string {
	low, critical := DiskLimits()
	free := float64(freeMB) / float64(totalMB) * 100
	switch {
	case free < float64(critical), current == "critical" && free < float64(critical+diskMargin):
		return "critical"
	case free < float64(low), current != "" && free < float64(low+diskMargin):
		return "low"
	}
	return ""
}

// DiskUse is what fills the disk of a node. Approximate: images share parts.
type DiskUse struct {
	DataMB      int64 `json:"data"`
	ImagesMB    int64 `json:"images"`
	RemovableMB int64 `json:"removable"`
}

const diskUseColumn = `CASE WHEN disk_data_mb IS NOT NULL THEN jsonb_build_object('data', disk_data_mb, 'images', disk_images_mb, 'removable', disk_removable_mb) END`

// recordDisk saves the disk of a node, and tells about it when it gets worse. Without a total it knows
// nothing: an older agent does not send it, and "0 free" would be false.
func recordDisk(ctx context.Context, tx pgx.Tx, organizationID, nodeID string, freeMB, totalMB int64, use *DiskUse) error {
	if totalMB <= 0 {
		return nil
	}
	freeMB = min(max(freeMB, 0), totalMB)
	var name, current string
	if err := tx.QueryRow(ctx, `SELECT name, disk_alert FROM nodes WHERE id = $1::uuid FOR UPDATE`, nodeID).Scan(&name, &current); err != nil {
		return fmt.Errorf("read the disk of the node: %w", err)
	}
	next := nextDiskAlert(current, freeMB, totalMB)
	if _, err := tx.Exec(ctx, `UPDATE nodes SET disk_free_mb = $2, disk_total_mb = $3, disk_alert = $4 WHERE id = $1::uuid`, nodeID, freeMB, totalMB, next); err != nil {
		return fmt.Errorf("save the disk of the node: %w", err)
	}
	if use != nil {
		if _, err := tx.Exec(ctx, `UPDATE nodes SET disk_data_mb = $2, disk_images_mb = $3, disk_removable_mb = $4 WHERE id = $1::uuid`,
			nodeID, max(use.DataMB, 0), max(use.ImagesMB, 0), max(use.RemovableMB, 0)); err != nil {
			return fmt.Errorf("save what fills the disk: %w", err)
		}
	}
	if next == current || next == "" || current == "critical" {
		return nil
	}
	severity, start := "warning", ""
	if next == "critical" {
		severity, start = "critical", "Urgent: "
	}
	message := fmt.Sprintf("%sonly %.1f GB are free, of %.1f GB (%d %%). Remove the images that nobody needs with \"norix nodes clean %s\", or give it a larger disk.",
		start, float64(freeMB)/1024, float64(totalMB)/1024, freeMB*100/totalMB, name)
	if err := EnqueueNotification(ctx, tx, organizationID, "", "node.disk_low", fmt.Sprintf("node.disk_low:%s:%s:%d", nodeID, next, time.Now().UnixNano()), map[string]string{
		"event": "node.disk_low", "severity": severity, "node_id": nodeID, "node_name": name, "message": message,
		"free_mb": strconv.FormatInt(freeMB, 10), "total_mb": strconv.FormatInt(totalMB, 10),
	}); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
		VALUES ($1::uuid, 'node.disk_low', $2, $3, 'node', $4)`, organizationID, severity, message, nodeID)
	return err
}
