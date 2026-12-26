package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AppDeployment is one deployment of an application, with the version that it made (#300).
type AppDeployment struct {
	ID        string    `json:"id"`
	Version   int64     `json:"version"`
	Status    string    `json:"status"` // pending, deploying, running, unready, failed, stopped, replaced
	Live      bool      `json:"live"`   // its version is the one that answers
	Source    string    `json:"source"` // deploy, rollback, auto-rollback
	Image     string    `json:"image"`
	ReleaseID string    `json:"release_id"` // to go back to it; empty when Norix no longer keeps that version
	At        time.Time `json:"at"`
}

// ListAppDeployments returns the last deployments of an application, newest first.
func ListAppDeployments(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) ([]AppDeployment, error) {
	var out []AppDeployment
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The id comes from the address of the browser, so it may be anything.
		rows, err := tx.Query(ctx, `
			WITH d AS (
				SELECT id, status, created_at, ROW_NUMBER() OVER (ORDER BY created_at DESC, id) AS place
				FROM deployments WHERE workload_id = (SELECT id FROM workloads WHERE id::text = $1)
			)
			SELECT d.id::text, COALESCE(r.generation, 0),
			       CASE WHEN d.place > 1 AND d.status IN ('pending', 'deploying') THEN 'replaced' ELSE d.status END,
			       -- After a failed update the previous version still answers (#576).
			       d.status = 'running' AND d.place = (SELECT MIN(place) FROM d WHERE status = 'running') AND EXISTS (
			           SELECT 1 FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
			           WHERE wr.workload_id::text = $1 AND wr.ready AND wr.container_id <> '' AND n.status = 'online'),
			       COALESCE(r.source, 'deploy'), COALESCE(r.image_or_source, ''), COALESCE(r.id::text, ''), d.created_at
			FROM d LEFT JOIN LATERAL (
				SELECT id, generation, source, image_or_source FROM workload_releases WHERE deployment_id = d.id ORDER BY created_at DESC LIMIT 1
			) r ON TRUE
			ORDER BY d.place LIMIT 20`, workloadID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d AppDeployment, err error) {
			err = row.Scan(&d.ID, &d.Version, &d.Status, &d.Live, &d.Source, &d.Image, &d.ReleaseID, &d.At)
			return d, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list deployments: %w", err)
	}
	return out, nil
}
