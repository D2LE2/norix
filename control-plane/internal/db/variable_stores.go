package db

import (
	"fmt"
	"strings"

	"github.com/xiron902224/norix/control-plane/internal/secrets"
)

// VariableScopeType matches PostgreSQL enum variable_scope_type (#249).
type VariableScopeType string

const (
	ScopeOrganization VariableScopeType = "organization"
	ScopeTeam         VariableScopeType = "team"
	ScopeProject      VariableScopeType = "project"
	ScopeEnvironment  VariableScopeType = "environment"
	ScopeApplication  VariableScopeType = "application"
)

// VariableScopeMergeOrder is lowest → highest priority for resolved env (#248 epic).
// Later layers override earlier keys with the same name.
var VariableScopeMergeOrder = []VariableScopeType{
	ScopeOrganization,
	ScopeTeam,
	ScopeProject,
	ScopeEnvironment,
	ScopeApplication,
}

// MergeScopedVariables merges maps in merge-order (last non-empty value wins per key).
func MergeScopedVariables(layers map[VariableScopeType]map[string]string) map[string]string {
	out := make(map[string]string)
	for _, scope := range VariableScopeMergeOrder {
		layer := layers[scope]
		if len(layer) == 0 {
			continue
		}
		for k, v := range layer {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			out[k] = v
		}
	}
	return out
}

// MaskVariableEntry masks secret values for list/get responses (#8 / #249).
// Non-secrets are returned unchanged.
func MaskVariableEntry(value string, isSecret bool) string {
	if !isSecret {
		return value
	}
	if value == "" {
		return ""
	}
	return EnvVarMaskedPlaceholder
}

// MaskVariableMap masks values where isSecret[key] is true; omitted keys stay visible.
func MaskVariableMap(values map[string]string, isSecret map[string]bool) map[string]string {
	if len(values) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = MaskVariableEntry(v, isSecret[k])
	}
	return out
}

func sealVariableValue(plain string) (ciphertext, nonce []byte, err error) {
	key, err := secrets.KeyFromEnv()
	if err != nil {
		if secrets.InsecureDevAllowed() {
			return []byte(plain), []byte(secrets.DevNonceMarker), nil
		}
		return nil, nil, fmt.Errorf("variable encryption requires NORIX_BUILD_SECRETS_KEY: %w", err)
	}
	return secrets.Encrypt(key, []byte(plain))
}

func openVariableValue(ciphertext, nonce []byte) (string, error) {
	if secrets.IsDevNonce(nonce) {
		return string(ciphertext), nil
	}
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return "", err
	}
	plain, err := secrets.Decrypt(key, ciphertext, nonce)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}