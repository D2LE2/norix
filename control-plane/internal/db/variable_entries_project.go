package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrProjectNotFound = errors.New("project not found")

func assertProjectInOrg(ctx context.Context, tx pgx.Tx, organizationID, projectID string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return fmt.Errorf("project_id is required")
	}
	var ok bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM projects WHERE id = $1::uuid AND organization_id = $2::uuid
		)`, projectID, organizationID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrProjectNotFound
	}
	return nil
}

func assertEnvironmentInProject(ctx context.Context, tx pgx.Tx, organizationID, projectID, environmentID string) error {
	environmentID = strings.TrimSpace(environmentID)
	if environmentID == "" {
		return fmt.Errorf("environment_id is required")
	}
	projectID = strings.TrimSpace(projectID)
	var ok bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM environments
			WHERE id = $1::uuid AND project_id = $2::uuid AND organization_id = $3::uuid
		)`, environmentID, projectID, organizationID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrEnvironmentNotFound
	}
	return nil
}

func validateProjectScope(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	if err := assertProjectInOrg(ctx, tx, organizationID, projectID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validateEnvironmentScope(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, environmentID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	if err := assertProjectInOrg(ctx, tx, organizationID, projectID); err != nil {
		return err
	}
	if err := assertEnvironmentInProject(ctx, tx, organizationID, projectID, environmentID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListProjectSharedVariables returns project-scoped shared entries (#253).
func ListProjectSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID string) ([]SharedVariableEntry, error) {
	projectID = strings.TrimSpace(projectID)
	if err := validateProjectScope(ctx, pool, organizationID, projectID); err != nil {
		return nil, err
	}
	return listScopedSharedVariables(ctx, pool, organizationID, ScopeProject, projectID)
}

// UpsertProjectSharedVariable creates or updates a project-scoped entry (#253).
func UpsertProjectSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, key, value string, isSecret bool) (SharedVariableEntry, error) {
	projectID = strings.TrimSpace(projectID)
	if err := validateProjectScope(ctx, pool, organizationID, projectID); err != nil {
		return SharedVariableEntry{}, err
	}
	return upsertScopedSharedVariable(ctx, pool, organizationID, ScopeProject, projectID, key, value, isSecret)
}

// DeleteProjectSharedVariable removes a key from the project store (#253).
func DeleteProjectSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, key string) error {
	projectID = strings.TrimSpace(projectID)
	if err := validateProjectScope(ctx, pool, organizationID, projectID); err != nil {
		return err
	}
	return deleteScopedSharedVariable(ctx, pool, organizationID, ScopeProject, projectID, key)
}

// ListEnvironmentSharedVariables returns environment-scoped shared entries (#253).
func ListEnvironmentSharedVariables(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, environmentID string) ([]SharedVariableEntry, error) {
	projectID = strings.TrimSpace(projectID)
	environmentID = strings.TrimSpace(environmentID)
	if err := validateEnvironmentScope(ctx, pool, organizationID, projectID, environmentID); err != nil {
		return nil, err
	}
	return listScopedSharedVariables(ctx, pool, organizationID, ScopeEnvironment, environmentID)
}

// UpsertEnvironmentSharedVariable creates or updates an environment-scoped entry (#253).
func UpsertEnvironmentSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, environmentID, key, value string, isSecret bool) (SharedVariableEntry, error) {
	projectID = strings.TrimSpace(projectID)
	environmentID = strings.TrimSpace(environmentID)
	if err := validateEnvironmentScope(ctx, pool, organizationID, projectID, environmentID); err != nil {
		return SharedVariableEntry{}, err
	}
	return upsertScopedSharedVariable(ctx, pool, organizationID, ScopeEnvironment, environmentID, key, value, isSecret)
}

// DeleteEnvironmentSharedVariable removes a key from the environment store (#253).
func DeleteEnvironmentSharedVariable(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, environmentID, key string) error {
	projectID = strings.TrimSpace(projectID)
	environmentID = strings.TrimSpace(environmentID)
	if err := validateEnvironmentScope(ctx, pool, organizationID, projectID, environmentID); err != nil {
		return err
	}
	return deleteScopedSharedVariable(ctx, pool, organizationID, ScopeEnvironment, environmentID, key)
}

// ProjectAndEnvironmentSharedVariableMaps loads plaintext maps for merge (#253).
func ProjectAndEnvironmentSharedVariableMaps(ctx context.Context, pool *pgxpool.Pool, organizationID, projectID, environmentID string) (map[string]string, map[string]string, error) {
	projectEntries, err := ListProjectSharedVariables(ctx, pool, organizationID, projectID)
	if err != nil {
		return nil, nil, err
	}
	envEntries, err := ListEnvironmentSharedVariables(ctx, pool, organizationID, projectID, environmentID)
	if err != nil {
		return nil, nil, err
	}
	return sharedVariablePlainMap(projectEntries), sharedVariablePlainMap(envEntries), nil
}

func sharedVariablePlainMap(entries []SharedVariableEntry) map[string]string {
	if len(entries) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.Key] = e.Value
	}
	return out
}
