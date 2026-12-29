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

// ErrWorkloadVariableRefNotFound when a ref row is missing.
var ErrWorkloadVariableRefNotFound = errors.New("workload variable ref not found")

// ErrVariableStoreNotFound when store_id is invalid for the tenant.
var ErrVariableStoreNotFound = errors.New("variable store not found")

// WorkloadVariableRef is an opt-in link from a workload to a shared store key (#254).
type WorkloadVariableRef struct {
	ID             string
	OrganizationID string
	WorkloadID     string
	StoreID        string
	ScopeType      VariableScopeType
	ScopeID        string
	EntryKey       string
	Alias          string
	IsSecret       bool
	CreatedAt      time.Time
}

// SharedVariableCatalogItem is a pickable shared key (no secret values) (#254).
type SharedVariableCatalogItem struct {
	StoreID   string
	ScopeType VariableScopeType
	ScopeID   string
	ScopeName string
	Key       string
	IsSecret  bool
}

// SharedVariableUsageStats aggregates usage without secret values (#255).
type SharedVariableUsageStats struct {
	KeysByScope       map[string]int32
	TotalKeys         int32
	TotalRefs         int32
	AppsWithRefs      int32
	TopKeysByRefCount []SharedVariableKeyUsage
	UnusedSharedKeys  []SharedVariableCatalogItem
}

// SharedVariableKeyUsage counts how many workloads reference a key.
type SharedVariableKeyUsage struct {
	StoreID   string
	ScopeType VariableScopeType
	Key       string
	RefCount  int32
	IsSecret  bool
}

func assertWorkloadInOrg(ctx context.Context, tx pgx.Tx, organizationID, workloadID string) (projectID, environmentID string, err error) {
	workloadID = strings.TrimSpace(workloadID)
	if workloadID == "" {
		return "", "", fmt.Errorf("workload_id is required")
	}
	err = tx.QueryRow(ctx, `
		SELECT project_id::text, COALESCE(environment_id::text, '')
		FROM workloads
		WHERE id = $1::uuid AND organization_id = $2::uuid`,
		workloadID, organizationID).Scan(&projectID, &environmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("workload not found")
	}
	return projectID, environmentID, err
}

// ListWorkloadVariableRefs returns refs for a workload (masked; no plaintext).
func ListWorkloadVariableRefs(ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID string) ([]WorkloadVariableRef, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	if _, _, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT r.id::text, r.organization_id::text, r.workload_id::text, r.store_id::text,
		       s.scope_type::text, s.scope_id::text, r.entry_key, COALESCE(r.alias, ''),
		       COALESCE(e.is_secret, false), r.created_at
		FROM workload_variable_refs r
		JOIN variable_stores s ON s.id = r.store_id AND s.organization_id = r.organization_id
		LEFT JOIN variable_entries e
		  ON e.store_id = r.store_id AND e.key = r.entry_key AND e.organization_id = r.organization_id
		WHERE r.workload_id = $1::uuid
		ORDER BY r.entry_key, r.alias`, workloadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkloadVariableRef
	for rows.Next() {
		var ref WorkloadVariableRef
		var scopeType string
		if err := rows.Scan(
			&ref.ID, &ref.OrganizationID, &ref.WorkloadID, &ref.StoreID,
			&scopeType, &ref.ScopeID, &ref.EntryKey, &ref.Alias,
			&ref.IsSecret, &ref.CreatedAt,
		); err != nil {
			return nil, err
		}
		ref.ScopeType = VariableScopeType(scopeType)
		out = append(out, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if out == nil {
		out = []WorkloadVariableRef{}
	}
	return out, nil
}

// UpsertWorkloadVariableRef attaches a shared key to a workload (#254).
func UpsertWorkloadVariableRef(
	ctx context.Context,
	pool *pgxpool.Pool,
	organizationID, workloadID, storeID, entryKey, alias string,
) (WorkloadVariableRef, error) {
	entryKey, err := normalizeVariableKey(entryKey)
	if err != nil {
		return WorkloadVariableRef{}, err
	}
	alias = strings.TrimSpace(alias)
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return WorkloadVariableRef{}, fmt.Errorf("store_id is required")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return WorkloadVariableRef{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return WorkloadVariableRef{}, err
	}
	projectID, environmentID, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID)
	if err != nil {
		return WorkloadVariableRef{}, err
	}
	teamID, err := TeamIDForProjectTx(ctx, tx, organizationID, projectID)
	if err != nil {
		return WorkloadVariableRef{}, err
	}

	// Only what ListSharedVariableCatalog offers: never the store of another application or team.
	var scopeType, scopeID string
	var isSecret bool
	err = tx.QueryRow(ctx, `
		SELECT s.scope_type::text, s.scope_id::text, e.is_secret
		FROM variable_stores s
		JOIN variable_entries e ON e.store_id = s.id AND e.organization_id = s.organization_id
		WHERE s.id = $1::uuid AND s.organization_id = $2::uuid AND e.key = $3
		  AND (
		    (s.scope_type = 'organization' AND s.scope_id = $2::uuid)
		    OR (s.scope_type = 'team' AND s.scope_id = NULLIF($4, '')::uuid)
		    OR (s.scope_type = 'project' AND s.scope_id = $5::uuid)
		    OR (s.scope_type = 'environment' AND s.scope_id = NULLIF($6, '')::uuid)
		  )`,
		storeID, organizationID, entryKey, teamID, projectID, environmentID).Scan(&scopeType, &scopeID, &isSecret)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkloadVariableRef{}, ErrVariableStoreNotFound
	}
	if err != nil {
		return WorkloadVariableRef{}, err
	}

	var ref WorkloadVariableRef
	err = tx.QueryRow(ctx, `
		INSERT INTO workload_variable_refs (organization_id, workload_id, store_id, entry_key, alias)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, NULLIF($5, ''))
		ON CONFLICT (workload_id, store_id, entry_key)
		DO UPDATE SET alias = EXCLUDED.alias
		RETURNING id::text, organization_id::text, workload_id::text, store_id::text,
		          entry_key, COALESCE(alias, ''), created_at`,
		organizationID, workloadID, storeID, entryKey, alias,
	).Scan(&ref.ID, &ref.OrganizationID, &ref.WorkloadID, &ref.StoreID, &ref.EntryKey, &ref.Alias, &ref.CreatedAt)
	if err != nil {
		return WorkloadVariableRef{}, err
	}
	ref.ScopeType = VariableScopeType(scopeType)
	ref.ScopeID = scopeID
	ref.IsSecret = isSecret
	if err := tx.Commit(ctx); err != nil {
		return WorkloadVariableRef{}, err
	}
	return ref, nil
}

// DeleteWorkloadVariableRef removes one opt-in ref.
func DeleteWorkloadVariableRef(ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID, storeID, entryKey string) error {
	entryKey, err := normalizeVariableKey(entryKey)
	if err != nil {
		return err
	}
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return fmt.Errorf("store_id is required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	if _, _, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM workload_variable_refs
		WHERE workload_id = $1::uuid AND store_id = $2::uuid AND entry_key = $3
		  AND organization_id = $4::uuid`,
		workloadID, storeID, entryKey, organizationID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrWorkloadVariableRefNotFound
	}
	return tx.Commit(ctx)
}

// ListSharedVariableCatalog returns shared keys available to a workload's ancestry (#254 picker).
func ListSharedVariableCatalog(ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID string) ([]SharedVariableCatalogItem, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	projectID, environmentID, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID)
	if err != nil {
		return nil, err
	}
	teamID, err := TeamIDForProjectTx(ctx, tx, organizationID, projectID)
	if err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, `
		SELECT s.id::text, s.scope_type::text, s.scope_id::text, e.key, e.is_secret,
		       CASE s.scope_type::text
		         WHEN 'organization' THEN 'organization'
		         WHEN 'team' THEN COALESCE((SELECT name FROM teams WHERE id = s.scope_id), 'team')
		         WHEN 'project' THEN COALESCE((SELECT name FROM projects WHERE id = s.scope_id), 'project')
		         WHEN 'environment' THEN COALESCE((SELECT name FROM environments WHERE id = s.scope_id), 'environment')
		         ELSE s.scope_type::text
		       END
		FROM variable_stores s
		JOIN variable_entries e ON e.store_id = s.id AND e.organization_id = s.organization_id
		WHERE s.organization_id = $1::uuid
		  AND s.scope_type IN ('organization', 'team', 'project', 'environment')
		  AND (
		    (s.scope_type = 'organization' AND s.scope_id = $1::uuid)
		    OR (s.scope_type = 'team' AND s.scope_id = NULLIF($2, '')::uuid)
		    OR (s.scope_type = 'project' AND s.scope_id = $3::uuid)
		    OR (s.scope_type = 'environment' AND s.scope_id = NULLIF($4, '')::uuid)
		  )
		ORDER BY
		  CASE s.scope_type::text
		    WHEN 'organization' THEN 1
		    WHEN 'team' THEN 2
		    WHEN 'project' THEN 3
		    WHEN 'environment' THEN 4
		    ELSE 9
		  END,
		  e.key`, organizationID, teamID, projectID, environmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SharedVariableCatalogItem
	for rows.Next() {
		var item SharedVariableCatalogItem
		var scopeType string
		if err := rows.Scan(&item.StoreID, &scopeType, &item.ScopeID, &item.Key, &item.IsSecret, &item.ScopeName); err != nil {
			return nil, err
		}
		item.ScopeType = VariableScopeType(scopeType)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if out == nil {
		out = []SharedVariableCatalogItem{}
	}
	return out, nil
}

// GetSharedVariableUsageStats returns org-wide usage aggregates (#255).
func GetSharedVariableUsageStats(ctx context.Context, pool *pgxpool.Pool, organizationID string) (SharedVariableUsageStats, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return SharedVariableUsageStats{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return SharedVariableUsageStats{}, err
	}

	stats := SharedVariableUsageStats{
		KeysByScope:       map[string]int32{},
		TopKeysByRefCount: []SharedVariableKeyUsage{},
		UnusedSharedKeys:  []SharedVariableCatalogItem{},
	}

	rows, err := tx.Query(ctx, `
		SELECT s.scope_type::text, COUNT(e.key)::int
		FROM variable_stores s
		LEFT JOIN variable_entries e ON e.store_id = s.id
		WHERE s.organization_id = $1::uuid
		  AND s.scope_type IN ('organization', 'team', 'project', 'environment')
		GROUP BY s.scope_type`, organizationID)
	if err != nil {
		return SharedVariableUsageStats{}, err
	}
	for rows.Next() {
		var scope string
		var count int32
		if err := rows.Scan(&scope, &count); err != nil {
			rows.Close()
			return SharedVariableUsageStats{}, err
		}
		stats.KeysByScope[scope] = count
		stats.TotalKeys += count
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SharedVariableUsageStats{}, err
	}

	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*)::int, COUNT(DISTINCT workload_id)::int
		FROM workload_variable_refs
		WHERE organization_id = $1::uuid`, organizationID).Scan(&stats.TotalRefs, &stats.AppsWithRefs); err != nil {
		return SharedVariableUsageStats{}, err
	}

	topRows, err := tx.Query(ctx, `
		SELECT r.store_id::text, s.scope_type::text, r.entry_key, COUNT(*)::int, COALESCE(BOOL_OR(e.is_secret), false)
		FROM workload_variable_refs r
		JOIN variable_stores s ON s.id = r.store_id
		LEFT JOIN variable_entries e
		  ON e.store_id = r.store_id AND e.key = r.entry_key AND e.organization_id = r.organization_id
		WHERE r.organization_id = $1::uuid
		GROUP BY r.store_id, s.scope_type, r.entry_key
		ORDER BY COUNT(*) DESC, r.entry_key
		LIMIT 10`, organizationID)
	if err != nil {
		return SharedVariableUsageStats{}, err
	}
	for topRows.Next() {
		var u SharedVariableKeyUsage
		var scopeType string
		if err := topRows.Scan(&u.StoreID, &scopeType, &u.Key, &u.RefCount, &u.IsSecret); err != nil {
			topRows.Close()
			return SharedVariableUsageStats{}, err
		}
		u.ScopeType = VariableScopeType(scopeType)
		stats.TopKeysByRefCount = append(stats.TopKeysByRefCount, u)
	}
	topRows.Close()
	if err := topRows.Err(); err != nil {
		return SharedVariableUsageStats{}, err
	}

	unusedRows, err := tx.Query(ctx, `
		SELECT s.id::text, s.scope_type::text, s.scope_id::text, e.key, e.is_secret, s.scope_type::text
		FROM variable_entries e
		JOIN variable_stores s ON s.id = e.store_id AND s.organization_id = e.organization_id
		WHERE e.organization_id = $1::uuid
		  AND s.scope_type IN ('organization', 'team', 'project', 'environment')
		  AND NOT EXISTS (
		    SELECT 1 FROM workload_variable_refs r
		    WHERE r.store_id = e.store_id AND r.entry_key = e.key AND r.organization_id = e.organization_id
		  )
		ORDER BY s.scope_type, e.key
		LIMIT 50`, organizationID)
	if err != nil {
		return SharedVariableUsageStats{}, err
	}
	for unusedRows.Next() {
		var item SharedVariableCatalogItem
		var scopeType string
		if err := unusedRows.Scan(&item.StoreID, &scopeType, &item.ScopeID, &item.Key, &item.IsSecret, &item.ScopeName); err != nil {
			unusedRows.Close()
			return SharedVariableUsageStats{}, err
		}
		item.ScopeType = VariableScopeType(scopeType)
		stats.UnusedSharedKeys = append(stats.UnusedSharedKeys, item)
	}
	unusedRows.Close()
	if err := unusedRows.Err(); err != nil {
		return SharedVariableUsageStats{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SharedVariableUsageStats{}, err
	}
	return stats, nil
}

// ListApplicationSharedVariables lists the application-scoped private store (#254).
func ListApplicationSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID string) ([]SharedVariableEntry, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	if _, _, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return listScopedSharedVariables(ctx, pool, organizationID, ScopeApplication, workloadID)
}

// UpsertApplicationSharedVariable writes into the application private store.
func UpsertApplicationSharedVariable(
	ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID, key, value string, isSecret bool,
) (SharedVariableEntry, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return SharedVariableEntry{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return SharedVariableEntry{}, err
	}
	if _, _, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID); err != nil {
		return SharedVariableEntry{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SharedVariableEntry{}, err
	}
	return upsertScopedSharedVariable(ctx, pool, organizationID, ScopeApplication, workloadID, key, value, isSecret)
}

// DeleteApplicationSharedVariable deletes from the application private store.
func DeleteApplicationSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, workloadID, key string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	if _, _, err := assertWorkloadInOrg(ctx, tx, organizationID, workloadID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return deleteScopedSharedVariable(ctx, pool, organizationID, ScopeApplication, workloadID, key)
}
