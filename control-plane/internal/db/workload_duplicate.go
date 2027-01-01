package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrCannotDuplicate has the reason, for the user.
var ErrCannotDuplicate = errors.New("this application cannot be duplicated")

// DuplicateWorkload creates an application with the settings of source, in another environment of its
// project (#617). Its volumes are new and empty. It has no domains, host port or preferred node, and it
// does not run until somebody deploys it.
func DuplicateWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID string, source Workload, environmentID, name string, omitVariables []string, actor AuditActor) (Workload, error) {
	if source.StackID != "" {
		return Workload{}, fmt.Errorf("%w: it belongs to a Compose file", ErrCannotDuplicate)
	}
	if source.Status == "deleting" {
		return Workload{}, fmt.Errorf("%w: it is being deleted", ErrCannotDuplicate)
	}
	copied := Workload{
		ProjectID: source.ProjectID, EnvironmentID: environmentID, Name: name, Runtime: source.Runtime,
		ImageOrSource: source.ImageOrSource, Environment: map[string]string{},
		CPUShares: source.CPUShares, MemoryLimitMB: source.MemoryLimitMB, ContainerPort: source.ContainerPort,
		SourceKind: source.SourceKind, GitURL: source.GitURL, GitRef: source.GitRef, DockerfilePath: source.DockerfilePath,
		ReplicaCount: source.ReplicaCount, ScheduleStrategy: source.ScheduleStrategy, RequireKVM: source.RequireKVM,
		PreferredZone: source.PreferredZone, AffinityLabels: source.AffinityLabels, AntiAffinityLabels: source.AntiAffinityLabels,
		ProbeSpec: source.ProbeSpec, VolumeMounts: source.VolumeMounts,
	}
	if source.SourceKind == "git" {
		copied.ImageOrSource = "" // its image is the one of a build that the new application does not have
	}
	// The shared ones are not copied: the new application gets the ones of its own environment (#678).
	for key, value := range source.OwnEnvironment {
		copied.Environment[key] = value
	}
	for _, key := range omitVariables {
		delete(copied.Environment, key)
	}

	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
		if copied, err = createWorkload(ctx, tx, tenantID, copied, actor); err != nil {
			return err
		}
		for _, sql := range []string{
			`UPDATE workloads w SET update_strategy = s.update_strategy, max_surge = s.max_surge, max_unavailable = s.max_unavailable, idle_seconds = s.idle_seconds,
				isolation_mode = s.isolation_mode, execution_runtime = s.execution_runtime
			 FROM workloads s WHERE s.id = $1::uuid AND w.id = $2::uuid`,
			// Without its limit, the copy would reach places that the first one cannot.
			`INSERT INTO workload_egress_policies (organization_id, workload_id, mode, allowlist)
			 SELECT organization_id, $2::uuid, mode, allowlist FROM workload_egress_policies WHERE workload_id = $1::uuid`,
			`INSERT INTO build_secrets (organization_id, workload_id, name, ciphertext, nonce)
			 SELECT organization_id, $2::uuid, name, ciphertext, nonce FROM build_secrets WHERE workload_id = $1::uuid`,
			// It can read the same repository. Nothing deploys it alone until a person says so.
			`INSERT INTO git_links (workload_id, organization_id, connection_id, repository_id)
			 SELECT $2::uuid, organization_id, connection_id, repository_id FROM git_links WHERE workload_id = $1::uuid`,
			// A shared variable of the first environment does not belong to the new one.
			`INSERT INTO workload_variable_refs (organization_id, workload_id, store_id, entry_key, alias)
			 SELECT r.organization_id, $2::uuid, r.store_id, r.entry_key, r.alias
			 FROM workload_variable_refs r JOIN variable_stores s ON s.id = r.store_id JOIN workloads w ON w.id = $2::uuid
			 WHERE r.workload_id = $1::uuid AND (s.scope_type <> 'environment' OR s.scope_id = w.environment_id)`,
		} {
			if _, err := tx.Exec(ctx, sql, source.ID, copied.ID); err != nil {
				return fmt.Errorf("copy the settings: %w", err)
			}
		}
		return writeAudit(ctx, tx, tenantID, "workload.duplicated", "workload", copied.ID, actor, map[string]string{
			"name": copied.Name, "from": source.ID,
		})
	})
	return copied, err
}
