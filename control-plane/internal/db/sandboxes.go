package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Sandbox struct {
	ID             string
	OrganizationID string
	ProjectID      string
	Name           string
	Template       string
	Status         string
	TTLSeconds     int32
	CPU            int32
	MemoryMB       int32
	EgressMode     string
	ExpiresAt      time.Time
	PoolReady      bool
}

const (
	defaultSandboxMemoryMB = 512
	maxSandboxTTLSeconds   = 7 * 86400
)

// ErrInvalidSandbox wraps the reasons why the settings of a sandbox are refused.
var ErrInvalidSandbox = errors.New("invalid sandbox")

// NormalizeSandbox applies the defaults and checks the limits. Use it before the quota, or a sandbox
// without a size would count as zero (#376).
func NormalizeSandbox(sandbox Sandbox) (Sandbox, error) {
	sandbox.Name = strings.TrimSpace(sandbox.Name)
	if sandbox.ProjectID == "" || sandbox.Name == "" {
		return Sandbox{}, fmt.Errorf("%w: project and name are required", ErrInvalidSandbox)
	}
	for _, setting := range []struct {
		name          string
		value         *int32
		initial, high int32
	}{
		{"ttl_seconds", &sandbox.TTLSeconds, 3600, maxSandboxTTLSeconds},
		{"cpu", &sandbox.CPU, 1, 64},
		{"memory_mb", &sandbox.MemoryMB, defaultSandboxMemoryMB, 262144},
	} {
		if *setting.value == 0 {
			*setting.value = setting.initial
		}
		if *setting.value < 0 || *setting.value > setting.high {
			return Sandbox{}, fmt.Errorf("%w: %s must be between 1 and %d", ErrInvalidSandbox, setting.name, setting.high)
		}
	}
	sandbox.Template = firstNonEmpty(sandbox.Template, "blank")
	switch sandbox.EgressMode {
	case "", "restricted":
		sandbox.EgressMode = "restricted"
	case "allow", "open":
		sandbox.EgressMode = "open"
	case "deny", "none":
		sandbox.EgressMode = "deny"
	default:
		return Sandbox{}, fmt.Errorf("%w: egress_mode must be restricted, open or deny", ErrInvalidSandbox)
	}
	return sandbox, nil
}

func CreateSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID string, sandbox Sandbox) (Sandbox, error) {
	sandbox, err := NormalizeSandbox(sandbox)
	if err != nil {
		return Sandbox{}, err
	}
	if HostedMode() {
		return Sandbox{}, ErrHostedSandbox
	}
	if !SandboxesAvailable(ctx) {
		return Sandbox{}, ErrNoContainerEngine
	}

	// Prefer claiming a warm-pool sandbox (already pool_ready + container).
	if !strings.HasPrefix(sandbox.Name, warmPoolNamePrefix) {
		if claimed, ok, claimErr := ClaimWarmPoolSandbox(ctx, pool, tenantID, sandbox); claimErr == nil && ok {
			return claimed, nil // The container starts again with the first command, if it is gone.
		}
	}

	expires := time.Now().UTC().Add(time.Duration(sandbox.TTLSeconds) * time.Second)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Sandbox{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Sandbox{}, err
	}
	// The name of a finished sandbox is free.
	if _, err := tx.Exec(ctx, `
		DELETE FROM sandboxes WHERE project_id = $1::uuid AND name = $2 AND status IN ('destroyed', 'expired')`,
		sandbox.ProjectID, sandbox.Name); err != nil {
		return Sandbox{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO sandboxes (organization_id, project_id, name, template, status, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready)
		VALUES ($1::uuid, $2::uuid, $3, $4, 'pending', $5, $6, $7, $8, $9, FALSE)
		RETURNING id::text, organization_id::text, project_id::text, name, template, status,
		          ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready`,
		tenantID, sandbox.ProjectID, sandbox.Name, sandbox.Template,
		sandbox.TTLSeconds, sandbox.CPU, sandbox.MemoryMB, sandbox.EgressMode, expires,
	).Scan(
		&sandbox.ID, &sandbox.OrganizationID, &sandbox.ProjectID, &sandbox.Name, &sandbox.Template, &sandbox.Status,
		&sandbox.TTLSeconds, &sandbox.CPU, &sandbox.MemoryMB, &sandbox.EgressMode, &sandbox.ExpiresAt, &sandbox.PoolReady,
	)
	if err != nil {
		return Sandbox{}, fmt.Errorf("create sandbox: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Sandbox{}, err
	}

	if err := EnsureSandboxContainer(ctx, sandbox); err != nil {
		_ = DestroySandbox(context.WithoutCancel(ctx), pool, tenantID, sandbox.ID)
		return Sandbox{}, err
	}
	if err := MarkSandboxReady(ctx, pool, tenantID, sandbox.ID, true); err != nil {
		return Sandbox{}, err
	}
	sandbox.Status = "ready"
	sandbox.PoolReady = true
	return sandbox, nil
}

func ListSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) ([]Sandbox, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	query := `
		SELECT id::text, organization_id::text, project_id::text, name, template, status,
		       ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready
		FROM sandboxes WHERE organization_id = $1::uuid`
	args := []any{tenantID}
	if projectID != "" {
		query += ` AND project_id = $2::uuid`
		args = append(args, projectID)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := tx.Query(ctx, query, args...)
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

func GetSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (Sandbox, error) {
	if strings.TrimSpace(sandboxID) == "" {
		return Sandbox{}, fmt.Errorf("sandbox id is required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Sandbox{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Sandbox{}, err
	}
	var item Sandbox
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, project_id::text, name, template, status,
		       ttl_seconds, cpu, memory_mb, egress_mode, expires_at, pool_ready
		FROM sandboxes WHERE id = $1::uuid AND organization_id = $2::uuid`,
		sandboxID, tenantID,
	).Scan(
		&item.ID, &item.OrganizationID, &item.ProjectID, &item.Name, &item.Template, &item.Status,
		&item.TTLSeconds, &item.CPU, &item.MemoryMB, &item.EgressMode, &item.ExpiresAt, &item.PoolReady,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Sandbox{}, fmt.Errorf("sandbox not found: %w", err)
		}
		return Sandbox{}, fmt.Errorf("get sandbox: %w", err)
	}
	return item, tx.Commit(ctx)
}

// ErrSandboxNotFound is returned when the sandbox does not exist in the tenant.
var ErrSandboxNotFound = errors.New("sandbox not found")

func DestroySandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE sandboxes SET status = 'destroyed', pool_ready = FALSE, updated_at = NOW()
		WHERE id = $1::uuid`, sandboxID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrSandboxNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// RemoveSandboxLeftovers tries again if this fails.
	return removeSandboxContainer(ctx, SandboxContainerName(sandboxID))
}

func GCExpiredSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE sandboxes SET status = 'expired', pool_ready = FALSE, updated_at = NOW()
		WHERE status NOT IN ('destroyed', 'expired') AND expires_at < NOW()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

// RemoveSandboxesOverDisk removes the sandboxes that wrote more than their limit: container engines
// cannot limit it on most file systems (#388).
func RemoveSandboxesOverDisk(ctx context.Context, pool *pgxpool.Pool, tenantID string) (removed []string, err error) {
	items, err := ListSandboxes(ctx, pool, tenantID, "")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, item := range items {
		if item.Status == "ready" {
			names = append(names, SandboxContainerName(item.ID))
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	written, err := writtenBySandboxes(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if written[SandboxContainerName(item.ID)] > sandboxDiskBytes() {
			if err := DestroySandbox(ctx, pool, tenantID, item.ID); err != nil {
				return removed, err
			}
			removed = append(removed, item.Name)
		}
	}
	return removed, nil
}

// RemoveSandboxLeftovers removes the containers of finished sandboxes: after an error, after a stopped
// control plane, or from versions that did not remove them. Containers of other installations on
// the same Docker are not in this database, so they stay.
func RemoveSandboxLeftovers(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	names, err := sandboxContainers(ctx)
	if err != nil || len(names) == 0 {
		return 0, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `
		SELECT found.name FROM unnest($1::text[]) AS found(name)
		JOIN sandboxes s ON starts_with(found.name, 'norix-sandbox-' || left(replace(s.id::text, '-', ''), 12))
		WHERE s.status IN ('destroyed', 'expired')`, names)
	if err != nil {
		return 0, err
	}
	leftovers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for i, name := range leftovers {
		if err := removeSandboxContainer(ctx, name); err != nil {
			return i, err
		}
	}
	return len(leftovers), nil
}
