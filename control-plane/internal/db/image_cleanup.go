package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NodeImage is an image that a node removed, or would remove (#732).
type NodeImage struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Removed   bool   `json:"removed,omitempty"`
	Error     string `json:"error,omitempty"`
	// The app that it is an old version of, when Norix built it.
	AppID   string `json:"app_id,omitempty"`
	AppName string `json:"app_name,omitempty"`
	// What no other image has. 0: unknown.
	FreesBytes int64 `json:"frees_bytes,omitempty"`
}

type ImageCleanup struct {
	ID, NodeID, Status  string // pending, done, failed
	ListOnly, Automatic bool
	Images              []NodeImage
	FreedBytes          int64
	Error               string
	CreatedAt           time.Time
	FinishedAt          *time.Time
}

var (
	ErrImageCleanupNotFound = errors.New("this cleanup does not exist")
	ErrNodeNotFound         = errors.New("node not found")
	// ErrImageCleanupRefused has the reason, for the user.
	ErrImageCleanupRefused = errors.New("the images of this node cannot be removed now")
)

const (
	// The agent answers with its next check-in, and then it needs some time to remove.
	imageCleanupWait = 15 * time.Minute
	// After this, the list that the person saw is old.
	imageListLife = time.Hour
)

// ImagesToKeep is what a node must know before it removes anything.
type ImagesToKeep struct {
	Automatic    bool
	Keep, Built  []string
	BuildCacheMB int64
}

// ListImagesToKeep returns the images that some app, version, job or build of the organization still needs,
// on any node: one that Norix built may not exist in any other place. Built has the rest of the builds.
func ListImagesToKeep(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (out ImagesToKeep, err error) {
	out.BuildCacheMB = 10240
	if value, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("NORIX_BUILD_CACHE_MB")), 10, 64); err == nil && value >= 0 {
		out.BuildCacheMB = value
	}
	for _, engine := range []string{"postgres", "mysql", "mariadb", "redis", "mongodb"} {
		if image, err := CatalogImageForEngine(engine); err == nil {
			out.Keep = append(out.Keep, image)
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT automatic_image_cleanup FROM nodes WHERE id = $1::uuid`, nodeID).Scan(&out.Automatic); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT image_or_source FROM workloads
			UNION SELECT image_or_source FROM workload_releases
			UNION SELECT image FROM scheduled_jobs`)
		if err != nil {
			return err
		}
		used, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		out.Keep = append(out.Keep, used...)
		// A build that ended a moment ago can still be on its way to its app.
		rows, err = tx.Query(ctx, `
			SELECT b.id::text, w.name, b.image, b.status IN ('pending', 'queued', 'building') OR b.updated_at > NOW() - INTERVAL '1 day'
			FROM builds b JOIN workloads w ON w.id = b.workload_id`)
		if err != nil {
			return err
		}
		var id, name, image string
		var recent bool
		_, err = pgx.ForEachRow(rows, []any{&id, &name, &image, &recent}, func() error {
			for _, tag := range []string{image, ImageTagFor(name, id)} {
				if recent {
					out.Keep = append(out.Keep, tag)
				} else {
					out.Built = append(out.Built, tag)
				}
			}
			return nil
		})
		return err
	})
	tidy := func(images []string) []string {
		slices.Sort(images)
		return slices.DeleteFunc(slices.Compact(images), func(image string) bool { return image == "" || image == "pending-build" })
	}
	out.Keep = tidy(out.Keep)
	out.Built = slices.DeleteFunc(tidy(out.Built), func(image string) bool { _, kept := slices.BinarySearch(out.Keep, image); return kept })
	return out, err
}

// SetImageCleanup turns the automatic cleanup of a node on or off.
func SetImageCleanup(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, automatic bool, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE nodes SET automatic_image_cleanup = $2, updated_at = NOW() WHERE id::text = $1`, nodeID, automatic)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNodeNotFound
		}
		return writeAudit(ctx, tx, tenantID, "node.image_cleanup", "node", nodeID, actor, map[string]string{"automatic": strconv.FormatBool(automatic)})
	})
}

const imageCleanupColumns = `id::text, node_id::text, status, list_only, automatic, images, freed_bytes, error, created_at, finished_at`

func scanImageCleanup(row pgx.CollectableRow) (item ImageCleanup, err error) {
	var images []byte
	if err := row.Scan(&item.ID, &item.NodeID, &item.Status, &item.ListOnly, &item.Automatic, &images, &item.FreedBytes, &item.Error, &item.CreatedAt, &item.FinishedAt); err != nil {
		return item, err
	}
	return item, json.Unmarshal(images, &item.Images)
}

// StartImageCleanup asks a node for its list, or to remove the images of a list that a person saw.
func StartImageCleanup(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, listID string, actor AuditActor) (item ImageCleanup, err error) {
	refused := func(why string) error { return fmt.Errorf("%w: %s", ErrImageCleanupRefused, why) }
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var name string
		var online, known, local bool
		err := tx.QueryRow(ctx, `SELECT name, status = 'online', disk_total_mb > 0, is_local FROM nodes WHERE id::text = $1 FOR UPDATE`, nodeID).Scan(&name, &online, &known, &local)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNodeNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case local:
			return refused("it is the server of the panel, without an agent")
		case !online:
			return refused("it does not answer")
		case !known:
			return refused("its agent is older or has no Docker: update it first")
		}
		if err := expireImageCleanups(ctx, tx); err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM image_cleanups WHERE node_id = $1::uuid AND status = 'pending')`, nodeID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return refused("another one has not ended")
		}
		images := []NodeImage{}
		if listID != "" {
			rows, err := tx.Query(ctx, `SELECT `+imageCleanupColumns+` FROM image_cleanups
				WHERE id::text = $1 AND node_id = $2::uuid AND list_only AND status = 'done' AND finished_at > NOW() - make_interval(secs => $3)`,
				listID, nodeID, imageListLife.Seconds())
			if err != nil {
				return err
			}
			list, err := pgx.CollectExactlyOneRow(rows, scanImageCleanup)
			if errors.Is(err, pgx.ErrNoRows) {
				return refused("ask for the list again")
			}
			if err != nil {
				return err
			}
			images = list.Images
		}
		raw, err := json.Marshal(images)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `INSERT INTO image_cleanups (organization_id, node_id, list_only, images)
			VALUES ($1::uuid, $2::uuid, $3, $4::jsonb) RETURNING `+imageCleanupColumns, tenantID, nodeID, listID == "", string(raw))
		if err != nil {
			return err
		}
		if item, err = pgx.CollectExactlyOneRow(rows, scanImageCleanup); err != nil || item.ListOnly {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "node.images_cleaned", "node", nodeID, actor, map[string]string{"name": name, "images": strconv.Itoa(len(images))})
	})
	return item, err
}

func expireImageCleanups(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE image_cleanups SET status = 'failed', error = 'the node did not answer in time', finished_at = NOW()
		WHERE status = 'pending' AND created_at < NOW() - make_interval(secs => $1)`, imageCleanupWait.Seconds())
	return err
}

// ListImageCleanups returns the last ones of a node, or only one by its id.
func ListImageCleanups(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, id string) (items []ImageCleanup, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := expireImageCleanups(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+imageCleanupColumns+` FROM image_cleanups
			WHERE ($1 = '' OR node_id::text = $1) AND ($2 = '' OR id::text = $2) ORDER BY created_at DESC, id LIMIT 20`, nodeID, id)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, scanImageCleanup)
		return err
	})
	return items, err
}

// PendingImageCleanup is what a person asked this node for, or nil.
func PendingImageCleanup(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (item *ImageCleanup, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+imageCleanupColumns+` FROM image_cleanups
			WHERE node_id = $1::uuid AND status = 'pending' AND created_at > NOW() - make_interval(secs => $2)`, nodeID, imageCleanupWait.Seconds())
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, scanImageCleanup)
		if len(found) > 0 {
			item = &found[0]
		}
		return err
	})
	return item, err
}

// nameApps says of which app each image is an old version, for the ones that Norix built.
func nameApps(ctx context.Context, tx pgx.Tx, images []NodeImage) error {
	names := make([]string, len(images))
	for i, image := range images {
		names[i] = image.Name
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT b.image, w.id::text, w.name FROM builds b JOIN workloads w ON w.id = b.workload_id WHERE b.image = ANY($1)`, names)
	if err != nil {
		return err
	}
	var name, id, app string
	_, err = pgx.ForEachRow(rows, []any{&name, &id, &app}, func() error {
		for i := range images {
			if images[i].Name == name {
				images[i].AppID, images[i].AppName = id, app
			}
		}
		return nil
	})
	return err
}

// ApplyImageCleanup saves the report of a node. Without an id, the node did it on its own.
func ApplyImageCleanup(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, report ImageCleanup) error {
	if report.Images == nil {
		report.Images = []NodeImage{}
	}
	for i := range report.Images {
		report.Images[i].Name, report.Images[i].Error = truncate(report.Images[i].Name, 500), truncate(report.Images[i].Error, 500)
	}
	status := "done"
	if report.Error != "" {
		status = "failed"
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := nameApps(ctx, tx, report.Images); err != nil {
			return err
		}
		images, err := json.Marshal(report.Images)
		if err != nil {
			return err
		}
		if report.ID != "" {
			_, err := tx.Exec(ctx, `UPDATE image_cleanups SET status = $3, images = $4::jsonb, freed_bytes = $5, error = $6, finished_at = NOW()
				WHERE id::text = $1 AND node_id = $2::uuid AND status = 'pending'`, report.ID, nodeID, status, string(images), max(report.FreedBytes, 0), truncate(report.Error, 1000))
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO image_cleanups (organization_id, node_id, status, automatic, images, freed_bytes, error, finished_at)
			VALUES ($1::uuid, $2::uuid, $3, TRUE, $4::jsonb, $5, $6, NOW())`, tenantID, nodeID, status, string(images), max(report.FreedBytes, 0), truncate(report.Error, 1000)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM image_cleanups WHERE node_id = $1::uuid AND status <> 'pending' AND id NOT IN (
			SELECT id FROM image_cleanups WHERE node_id = $1::uuid ORDER BY created_at DESC LIMIT 50)`, nodeID)
		return err
	})
}
