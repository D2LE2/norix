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

// SandboxNameReserved is for the ones that the panel prepares: it removes them when it does not need them.
func SandboxNameReserved(name string) bool {
	return strings.HasPrefix(strings.TrimSpace(name), warmPoolNamePrefix)
}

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
		  AND state = 'running' AND node_id IS NULL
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
	return querySandboxes(ctx, tx, `WHERE s.name LIKE $1 AND s.state = 'running' AND s.node_id IS NULL`, warmPoolNamePrefix+"%")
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
	var id string
	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM sandboxes
		WHERE name LIKE $1 AND state = 'running' AND pool_ready AND node_id IS NULL
		  AND template = $2 AND cpu = $3 AND memory_mb = $4 AND egress_mode = $5
		  AND expires_at > NOW() + $6 * INTERVAL '1 second'
		ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED`,
		warmPoolNamePrefix+"%", want.Template, want.CPU, want.MemoryMB, want.EgressMode, want.TTLSeconds).Scan(&id); err != nil {
		return Sandbox{}, false, nil
	}
	expires := time.Now().UTC().Add(time.Duration(want.TTLSeconds) * time.Second)
	if _, err := tx.Exec(ctx, `UPDATE sandboxes SET project_id = $2::uuid, name = $3, ttl_seconds = $4, expires_at = $5, updated_at = NOW() WHERE id = $1::uuid`,
		id, want.ProjectID, want.Name, want.TTLSeconds, expires); err != nil {
		return Sandbox{}, false, err
	}
	item, err := oneSandbox(ctx, tx, id)
	if err != nil {
		return Sandbox{}, false, err
	}
	return item, true, tx.Commit(ctx)
}

// MarkSandboxReady sets state/pool_ready after the runtime container is up.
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
		UPDATE sandboxes SET state = 'running', tier = 'container', pool_ready = $3, updated_at = NOW()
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
