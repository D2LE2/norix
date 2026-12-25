package db

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const warmPoolNamePrefix = "warm-"

// WarmPoolTarget is how many started sandboxes to keep per organization. They use memory all the
// time, so the default is none.
func WarmPoolTarget() int {
	raw := strings.TrimSpace(firstNonEmpty(
		os.Getenv("NORIX_SANDBOX_WARM_POOL_SIZE"),
		os.Getenv("NORIX_SANDBOX_WARM_POOL"),
	))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	if n > 32 {
		return 32
	}
	return n
}

// EnsureSandboxWarmPool keeps N ready+pool_ready warm sandboxes and their containers.
func EnsureSandboxWarmPool(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	target := WarmPoolTarget()
	items, err := listWarmPoolSandboxes(ctx, pool, tenantID)
	if err != nil {
		return err
	}
	// The setting can be lower now, or none.
	for len(items) > target {
		if err := DestroySandbox(ctx, pool, tenantID, items[0].ID); err != nil {
			return err
		}
		items = items[1:]
	}
	if _, err := containerEngine(); err != nil || target == 0 {
		return nil
	}
	projectID, err := firstProjectID(ctx, pool, tenantID)
	if err != nil || projectID == "" {
		return nil
	}
	ready, err := countWarmPoolReady(ctx, pool, tenantID)
	if err != nil {
		return err
	}
	for ready < int64(target) {
		_, createErr := CreateSandbox(ctx, pool, tenantID, Sandbox{
			ProjectID:  projectID,
			Name:       fmt.Sprintf("%s%d-%d", warmPoolNamePrefix, time.Now().UTC().UnixNano(), ready),
			Template:   warmPoolTemplate(),
			TTLSeconds: 86400,
			CPU:        1,
			MemoryMB:   defaultSandboxMemoryMB, // or no request would match it
			EgressMode: "restricted",
		})
		if createErr != nil {
			return createErr
		}
		ready++
	}
	for _, item := range items {
		if err := EnsureSandboxContainer(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func warmPoolTemplate() string {
	if v := strings.TrimSpace(os.Getenv("NORIX_SANDBOX_WARM_TEMPLATE")); v != "" {
		return v
	}
	return "blank"
}

func firstProjectID(ctx context.Context, pool *pgxpool.Pool, tenantID string) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT id::text FROM projects WHERE organization_id = $1::uuid ORDER BY created_at LIMIT 1`, tenantID).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func countWarmPoolReady(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	var n int64
	err = tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM sandboxes
		WHERE organization_id = $1::uuid
		  AND name LIKE $2
		  AND status = 'ready'
		  AND pool_ready = TRUE
		  AND expires_at > NOW()`,
		tenantID, warmPoolNamePrefix+"%",
	).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}

func listWarmPoolSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string) ([]Sandbox, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, organization_id::text, project_id::text, name, template, status,
		       ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready
		FROM sandboxes
		WHERE organization_id = $1::uuid AND name LIKE $2 AND status = 'ready'`,
		tenantID, warmPoolNamePrefix+"%",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Sandbox, 0)
	for rows.Next() {
		var item Sandbox
		if err := rows.Scan(
			&item.ID, &item.OrganizationID, &item.ProjectID, &item.Name, &item.Template, &item.Status,
			&item.TTLSeconds, &item.CPU, &item.MemoryMB, &item.EgressMode, &item.ExpiresAt, &item.PoolReady,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

// ClaimWarmPoolSandbox gives a started sandbox to the user. Its container cannot change, so it must
// have what the user asked for, and live long enough.
func ClaimWarmPoolSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID string, want Sandbox) (Sandbox, bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Sandbox{}, false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Sandbox{}, false, err
	}
	var item Sandbox
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, project_id::text, name, template, status,
		       ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready
		FROM sandboxes
		WHERE organization_id = $1::uuid
		  AND name LIKE $2
		  AND status = 'ready'
		  AND pool_ready = TRUE
		  AND template = $3 AND cpu = $4 AND memory_mb = $5 AND egress_mode = $6
		  AND expires_at > NOW() + $7 * INTERVAL '1 second'
		ORDER BY created_at
		LIMIT 1
		FOR UPDATE SKIP LOCKED`,
		tenantID, warmPoolNamePrefix+"%", want.Template, want.CPU, want.MemoryMB, want.EgressMode, want.TTLSeconds,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.Name, &item.Template, &item.Status,
		&item.TTLSeconds, &item.CPU, &item.MemoryMB, &item.EgressMode, &item.ExpiresAt, &item.PoolReady,
	)
	if err != nil {
		_ = tx.Rollback(ctx)
		return Sandbox{}, false, nil
	}
	expires := time.Now().UTC().Add(time.Duration(want.TTLSeconds) * time.Second)
	err = tx.QueryRow(ctx, `
		UPDATE sandboxes SET
			project_id = $2::uuid,
			name = $3,
			ttl_seconds = $4,
			expires_at = $5,
			status = 'ready',
			pool_ready = TRUE,
			updated_at = NOW()
		WHERE id = $1::uuid
		RETURNING id::text, organization_id::text, project_id::text, name, template, status,
		          ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready`,
		item.ID, want.ProjectID, want.Name, want.TTLSeconds, expires,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.Name, &item.Template, &item.Status,
		&item.TTLSeconds, &item.CPU, &item.MemoryMB, &item.EgressMode, &item.ExpiresAt, &item.PoolReady,
	)
	if err != nil {
		return Sandbox{}, false, err
	}
	return item, true, tx.Commit(ctx)
}

// MarkSandboxReady sets status/pool_ready after the runtime container is up.
func MarkSandboxReady(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, poolReady bool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE sandboxes SET status = 'ready', pool_ready = $3, updated_at = NOW()
		WHERE id = $1::uuid AND organization_id = $2::uuid`,
		sandboxID, tenantID, poolReady)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
