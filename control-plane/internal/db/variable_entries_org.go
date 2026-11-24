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

// ErrSharedVariableNotFound is returned when a key is missing in the org store.
var ErrSharedVariableNotFound = errors.New("shared variable not found")

// SharedVariableEntry is one organization-scoped variable entry (#251).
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

func ensureOrganizationVariableStore(ctx context.Context, tx pgx.Tx, organizationID string) (string, error) {
	var storeID string
	err := tx.QueryRow(ctx, `
		INSERT INTO variable_stores (organization_id, scope_type, scope_id, description)
		VALUES ($1::uuid, 'organization', $1::uuid, '')
		ON CONFLICT (organization_id, scope_type, scope_id)
		DO UPDATE SET updated_at = NOW()
		RETURNING id::text`, organizationID).Scan(&storeID)
	if err != nil {
		return "", err
	}
	return storeID, nil
}

// ListOrganizationSharedVariables returns org shared entries; secrets are returned as plaintext
// for masking at the API layer.
func ListOrganizationSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]SharedVariableEntry, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	storeID, err := ensureOrganizationVariableStore(ctx, tx, organizationID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT key, ciphertext, nonce, is_secret, updated_at
		FROM variable_entries
		WHERE store_id = $1::uuid
		ORDER BY key`, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SharedVariableEntry
	for rows.Next() {
		var key string
		var ct, nonce []byte
		var isSecret bool
		var updatedAt time.Time
		if err := rows.Scan(&key, &ct, &nonce, &isSecret, &updatedAt); err != nil {
			return nil, err
		}
		plain, err := openVariableValue(ct, nonce)
		if err != nil {
			return nil, fmt.Errorf("open variable %q: %w", key, err)
		}
		out = append(out, SharedVariableEntry{
			Key:       key,
			Value:     plain,
			IsSecret:  isSecret,
			UpdatedAt: updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if out == nil {
		out = []SharedVariableEntry{}
	}
	return out, nil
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

// UpsertOrganizationSharedVariable creates or updates one org shared entry.
func UpsertOrganizationSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, key, value string, isSecret bool) (SharedVariableEntry, error) {
	key, err := normalizeVariableKey(key)
	if err != nil {
		return SharedVariableEntry{}, err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return SharedVariableEntry{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return SharedVariableEntry{}, err
	}
	storeID, err := ensureOrganizationVariableStore(ctx, tx, organizationID)
	if err != nil {
		return SharedVariableEntry{}, err
	}

	var existingPlain string
	var ct, nonce []byte
	err = tx.QueryRow(ctx, `
		SELECT ciphertext, nonce
		FROM variable_entries
		WHERE store_id = $1::uuid AND key = $2`, storeID, key).Scan(&ct, &nonce)
	isNew := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !isNew {
		return SharedVariableEntry{}, err
	}
	if !isNew {
		existingPlain, err = openVariableValue(ct, nonce)
		if err != nil {
			return SharedVariableEntry{}, err
		}
	}

	plain, err := resolveSharedVariablePlain(existingPlain, value, isNew)
	if err != nil {
		return SharedVariableEntry{}, err
	}

	ct, nonce, err = sealVariableValue(plain)
	if err != nil {
		return SharedVariableEntry{}, err
	}

	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO variable_entries (organization_id, store_id, key, ciphertext, nonce, is_secret)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)
		ON CONFLICT (store_id, key)
		DO UPDATE SET ciphertext = EXCLUDED.ciphertext, nonce = EXCLUDED.nonce,
		              is_secret = EXCLUDED.is_secret, updated_at = NOW()
		RETURNING updated_at`,
		organizationID, storeID, key, ct, nonce, isSecret).Scan(&updatedAt)
	if err != nil {
		return SharedVariableEntry{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SharedVariableEntry{}, err
	}
	return SharedVariableEntry{
		Key:       key,
		Value:     plain,
		IsSecret:  isSecret,
		UpdatedAt: updatedAt,
	}, nil
}

// DeleteOrganizationSharedVariable removes one key from the org store.
func DeleteOrganizationSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, key string) error {
	key, err := normalizeVariableKey(key)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	storeID, err := ensureOrganizationVariableStore(ctx, tx, organizationID)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM variable_entries
		WHERE store_id = $1::uuid AND key = $2`, storeID, key)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrSharedVariableNotFound
	}
	return tx.Commit(ctx)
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