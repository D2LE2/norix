package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrSharedVariableNotFound is returned when a key is missing in a scoped store.
var ErrSharedVariableNotFound = errors.New("shared variable not found")

// SharedVariableEntry is one scoped variable entry (#251 / ADR-007).
type SharedVariableEntry struct {
	Key       string
	Value     string
	IsSecret  bool
	UpdatedAt time.Time
}

func normalizeVariableKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("key is required")
	}
	return key, nil
}

func resolveSharedVariablePlain(existing string, incoming string, isNew bool) (string, error) {
	incoming = strings.TrimSpace(incoming)
	if incoming == "" {
		return "", fmt.Errorf("value is required")
	}
	if incoming == EnvVarMaskedPlaceholder {
		if isNew {
			return "", fmt.Errorf("value is required")
		}
		if existing == "" {
			return "", fmt.Errorf("value is required")
		}
		return existing, nil
	}
	return incoming, nil
}

// ListOrganizationSharedVariables returns org shared entries; secrets are returned as plaintext
// for masking at the API layer.
func ListOrganizationSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]SharedVariableEntry, error) {
	return listScopedSharedVariables(ctx, pool, organizationID, ScopeOrganization, organizationID)
}

// UpsertOrganizationSharedVariable creates or updates one org shared entry.
func UpsertOrganizationSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, key, value string, isSecret bool) (SharedVariableEntry, error) {
	return upsertScopedSharedVariable(ctx, pool, organizationID, ScopeOrganization, organizationID, key, value, isSecret)
}

// DeleteOrganizationSharedVariable removes one key from the org store.
func DeleteOrganizationSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, key string) error {
	return deleteScopedSharedVariable(ctx, pool, organizationID, ScopeOrganization, organizationID, key)
}

// SharedVariableEntryForAPI masks secrets for list/get responses (#251).
func SharedVariableEntryForAPI(entry SharedVariableEntry) SharedVariableEntry {
	return SharedVariableEntry{
		Key:       entry.Key,
		Value:     MaskVariableEntry(entry.Value, entry.IsSecret),
		IsSecret:  entry.IsSecret,
		UpdatedAt: entry.UpdatedAt,
	}
}
