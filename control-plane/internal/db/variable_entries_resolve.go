package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ResolveWorkloadEnvInput carries IDs needed for full shared-scope merge (#250).
type ResolveWorkloadEnvInput struct {
	OrganizationID string
	TeamID         string
	ProjectID      string
	EnvironmentID  string
	WorkloadID     string
	WorkloadEnv    map[string]string
}

// VariablesError says which variable of an application cannot be used, and why. It is for a person.
type VariablesError struct{ Key, Reason string }

func (e *VariablesError) Error() string { return fmt.Sprintf("variable %q %s", e.Key, e.Reason) }

func (w Workload) variablesReady() error {
	if w.VariablesError != nil {
		return w.VariablesError
	}
	return nil
}

func unreadableVariable(key string) error {
	return &VariablesError{Key: key, Reason: "cannot be read: it was saved with another NORIX_BUILD_SECRETS_KEY. Save its value again"}
}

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
			return nil, unreadableVariable(key)
		}
		out[key] = plain
	}
	return out, rows.Err()
}

// resolveWorkloadVariableRefs loads opt-in shared keys for a workload (#254).
// Alias (when set) becomes the env key; otherwise entry_key is used.
func resolveWorkloadVariableRefs(ctx context.Context, tx pgx.Tx, workloadID string) (map[string]string, error) {
	if workloadID == "" {
		return map[string]string{}, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT r.entry_key, COALESCE(NULLIF(TRIM(r.alias), ''), r.entry_key), e.ciphertext, e.nonce
		FROM workload_variable_refs r
		JOIN variable_entries e
		  ON e.store_id = r.store_id AND e.key = r.entry_key AND e.organization_id = r.organization_id
		WHERE r.workload_id = $1::uuid`, workloadID)
	if err != nil {
		return nil, fmt.Errorf("list workload variable refs: %w", err)
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var entryKey, envKey string
		var ct, nonce []byte
		if err := rows.Scan(&entryKey, &envKey, &ct, &nonce); err != nil {
			return nil, err
		}
		plain, err := openVariableValue(ct, nonce)
		if err != nil {
			return nil, unreadableVariable(entryKey)
		}
		out[envKey] = plain
	}
	return out, rows.Err()
}

func envStrictEnabled() bool {
	v := strings.TrimSpace(os.Getenv("NORIX_ENV_STRICT"))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

// mergeWithStrict overlays next onto base; when NORIX_ENV_STRICT=1, duplicate keys with different values fail.
func mergeWithStrict(base, next map[string]string, layer string) (map[string]string, error) {
	if len(next) == 0 {
		return base, nil
	}
	if base == nil {
		base = map[string]string{}
	}
	strict := envStrictEnabled()
	for k, v := range next {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if strict {
			if prev, ok := base[k]; ok && prev != v {
				return nil, &VariablesError{Key: k, Reason: fmt.Sprintf("has another value in %s, and NORIX_ENV_STRICT does not allow it", layer)}
			}
		}
		base[k] = v
	}
	return base, nil
}

// ResolveWorkloadEnv merges shared scopes + refs + workload-local env (#250 / #254).
// Order (later wins): organization → team → project → environment → application store → refs → env_vars.
func ResolveWorkloadEnv(ctx context.Context, tx pgx.Tx, in ResolveWorkloadEnvInput) (map[string]string, error) {
	orgMap, err := scopedVariablePlainMap(ctx, tx, in.OrganizationID, ScopeOrganization, in.OrganizationID)
	if err != nil {
		return nil, err
	}
	teamMap, err := scopedVariablePlainMap(ctx, tx, in.OrganizationID, ScopeTeam, in.TeamID)
	if err != nil {
		return nil, err
	}
	projectMap, err := scopedVariablePlainMap(ctx, tx, in.OrganizationID, ScopeProject, in.ProjectID)
	if err != nil {
		return nil, err
	}
	envMap, err := scopedVariablePlainMap(ctx, tx, in.OrganizationID, ScopeEnvironment, in.EnvironmentID)
	if err != nil {
		return nil, err
	}
	appStoreMap, err := scopedVariablePlainMap(ctx, tx, in.OrganizationID, ScopeApplication, in.WorkloadID)
	if err != nil {
		return nil, err
	}
	refMap, err := resolveWorkloadVariableRefs(ctx, tx, in.WorkloadID)
	if err != nil {
		return nil, err
	}

	merged := map[string]string{}
	for _, layer := range []struct {
		name string
		vars map[string]string
	}{
		{"the organization", orgMap}, {"the team", teamMap}, {"the project", projectMap}, {"the environment", envMap},
		{"the app store", appStoreMap}, {"a reference", refMap}, {"the app", in.WorkloadEnv},
	} {
		if merged, err = mergeWithStrict(merged, layer.vars, layer.name); err != nil {
			return nil, err
		}
	}
	return merged, tracesEnvironment(ctx, tx, in, merged)
}
