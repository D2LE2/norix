package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// scopedVariablePlainMap loads decrypted key→value entries for one store scope.
func scopedVariablePlainMap(ctx context.Context, tx pgx.Tx, organizationID string, scopeType VariableScopeType, scopeID string) (map[string]string, error) {
	if scopeID == "" {
		return map[string]string{}, nil
	}
	var storeID string
	err := tx.QueryRow(ctx, `
		SELECT id::text FROM variable_stores
		WHERE organization_id = $1::uuid AND scope_type = $2 AND scope_id = $3::uuid`,
		organizationID, string(scopeType), scopeID).Scan(&storeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup %s variable store: %w", scopeType, err)
	}
	rows, err := tx.Query(ctx, `
		SELECT key, ciphertext, nonce
		FROM variable_entries
		WHERE store_id = $1::uuid`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var key string
		var ct, nonce []byte
		if err := rows.Scan(&key, &ct, &nonce); err != nil {
			return nil, err
		}
		plain, err := openVariableValue(ct, nonce)
		if err != nil {
			return nil, fmt.Errorf("open variable %q: %w", key, err)
		}
		out[key] = plain
	}
	return out, rows.Err()
}

// ResolveWorkloadEnv merges organization and team shared variables with workload-local env (#252).
// Later layers win: organization → team → workload env_vars.
func ResolveWorkloadEnv(ctx context.Context, tx pgx.Tx, organizationID, teamID string, workloadEnv map[string]string) (map[string]string, error) {
	orgMap, err := scopedVariablePlainMap(ctx, tx, organizationID, ScopeOrganization, organizationID)
	if err != nil {
		return nil, err
	}
	teamMap, err := scopedVariablePlainMap(ctx, tx, organizationID, ScopeTeam, teamID)
	if err != nil {
		return nil, err
	}
	merged := MergeScopedVariables(map[VariableScopeType]map[string]string{
		ScopeOrganization: orgMap,
		ScopeTeam:         teamMap,
	})
	if workloadEnv == nil {
		workloadEnv = map[string]string{}
	}
	for k, v := range workloadEnv {
		merged[k] = v
	}
	return merged, nil
}