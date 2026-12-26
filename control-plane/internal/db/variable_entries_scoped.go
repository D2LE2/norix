package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func ensureVariableStore(ctx context.Context, tx pgx.Tx, organizationID string, scopeType VariableScopeType, scopeID string) (string, error) {
	var storeID string
	err := tx.QueryRow(ctx, `
		INSERT INTO variable_stores (organization_id, scope_type, scope_id, description)
		VALUES ($1::uuid, $2::variable_scope_type, $3::uuid, '')
		ON CONFLICT (organization_id, scope_type, scope_id)
		DO UPDATE SET updated_at = NOW()
		RETURNING id::text`, organizationID, string(scopeType), scopeID).Scan(&storeID)
	if err != nil {
		return "", err
	}
	return storeID, nil
}

func listScopedSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID string, scopeType VariableScopeType, scopeID string) ([]SharedVariableEntry, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	storeID, err := ensureVariableStore(ctx, tx, organizationID, scopeType, scopeID)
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

func upsertScopedSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID string, scopeType VariableScopeType, scopeID, key, value string, isSecret bool) (SharedVariableEntry, error) {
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
	storeID, err := ensureVariableStore(ctx, tx, organizationID, scopeType, scopeID)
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

func deleteScopedSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID string, scopeType VariableScopeType, scopeID, key string) error {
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
	storeID, err := ensureVariableStore(ctx, tx, organizationID, scopeType, scopeID)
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
