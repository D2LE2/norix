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

func assertTeamInOrg(ctx context.Context, tx pgx.Tx, organizationID, teamID string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM teams WHERE organization_id = $1::uuid AND id = $2::uuid
		)`, organizationID, teamID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("team not found")
	}
	return nil
}

func ensureTeamVariableStore(ctx context.Context, tx pgx.Tx, organizationID, teamID string) (string, error) {
	if err := assertTeamInOrg(ctx, tx, organizationID, teamID); err != nil {
		return "", err
	}
	var storeID string
	err := tx.QueryRow(ctx, `
		INSERT INTO variable_stores (organization_id, scope_type, scope_id, description)
		VALUES ($1::uuid, 'team', $2::uuid, '')
		ON CONFLICT (organization_id, scope_type, scope_id)
		DO UPDATE SET updated_at = NOW()
		RETURNING id::text`, organizationID, teamID).Scan(&storeID)
	if err != nil {
		return "", err
	}
	return storeID, nil
}

// ListTeamSharedVariables returns team shared entries (#252).
func ListTeamSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID, teamID string) ([]SharedVariableEntry, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return nil, fmt.Errorf("team_id is required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	storeID, err := ensureTeamVariableStore(ctx, tx, organizationID, teamID)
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

// UpsertTeamSharedVariable creates or updates one team shared entry (#252).
func UpsertTeamSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, teamID, key, value string, isSecret bool) (SharedVariableEntry, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return SharedVariableEntry{}, fmt.Errorf("team_id is required")
	}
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
	storeID, err := ensureTeamVariableStore(ctx, tx, organizationID, teamID)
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

// DeleteTeamSharedVariable removes one key from the team store (#252).
func DeleteTeamSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, teamID, key string) error {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return fmt.Errorf("team_id is required")
	}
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
	storeID, err := ensureTeamVariableStore(ctx, tx, organizationID, teamID)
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
