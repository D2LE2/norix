package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PreviewWorkloadName is the stable workload name for a PR preview (#21).
func PreviewWorkloadName(repo string, prNumber int32) string {
	return fmt.Sprintf("pr-%d-%s", max(prNumber, 1), previewRepo(repo))
}

// findPreviewWorkload returns the id and name of the live application of a preview, or "". Until
// 1.0.0-rc.1 the name was only "pr-<number>", so an old one counts only if it has this repository.
func findPreviewWorkload(ctx context.Context, tx pgx.Tx, projectID, repo string, prNumber int32) (id, name string, err error) {
	repo = strings.ToLower(strings.TrimSpace(repo))
	err = tx.QueryRow(ctx, `
		SELECT id::text, name FROM workloads
		WHERE project_id = $1::uuid AND status <> 'deleting' AND (name = $2
			OR (name = $3 AND regexp_replace(lower(git_url), '\.git/?$', '') LIKE ANY (ARRAY['%/' || $4::text, '%:' || $4::text])))
		ORDER BY name = $2 DESC LIMIT 1 FOR UPDATE`,
		projectID, PreviewWorkloadName(repo, prNumber), fmt.Sprintf("pr-%d", max(prNumber, 1)),
		strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(repo)).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return id, name, err
}

// FindPreviewWorkload returns the live application of a preview, and false when there is none.
func FindPreviewWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, repo string, prNumber int32) (Workload, bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Workload{}, false, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Workload{}, false, err
	}
	_, name, err := findPreviewWorkload(ctx, tx, projectID, repo, prNumber)
	if err != nil || name == "" {
		return Workload{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Workload{}, false, err
	}
	workload, err := FindWorkloadByName(ctx, pool, tenantID, projectID, name)
	return workload, err == nil, err
}

// FindWorkloadByName returns a non-deleting workload in a project by exact name.
func FindWorkloadByName(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, name string) (Workload, error) {
	name = strings.TrimSpace(name)
	if projectID == "" || name == "" {
		return Workload{}, fmt.Errorf("project and name are required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Workload{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Workload{}, err
	}
	var workload Workload
	var environmentText string
	var affinityText, antiText string
	var probeRaw, mountsRaw string
	err = tx.QueryRow(ctx, `
		SELECT id::text, organization_id::text, project_id::text, environment_id::text, name, runtime, image_or_source, env_vars::text,
		       cpu_shares, memory_limit_mb, COALESCE(domain, ''), status,
		       desired_generation, observed_generation, COALESCE(host_port, 0), container_port,
		       COALESCE(assigned_node_id::text, ''), container_id, last_error, desired_action,
		       source_kind, git_url, git_ref, dockerfile_path, COALESCE(latest_build_id::text, ''),
		       replica_count, schedule_strategy, require_kvm, preferred_zone, affinity_labels::text, anti_affinity_labels::text,
		       COALESCE(isolation_mode, 'container'), COALESCE(execution_runtime, 'docker'),
		       COALESCE(stack_id::text, ''), COALESCE(compose_service, ''), COALESCE(compose_spec::text, '{}'),
		       COALESCE(NULLIF(update_strategy, ''), 'rolling'), COALESCE(max_surge, 1), COALESCE(max_unavailable, 0),
		       COALESCE(probe_spec::text, '{}'),
		       COALESCE(volume_mounts::text, '[]'), COALESCE(volume_pending_op::text, ''), COALESCE(volume_backups::text, '[]')
		FROM workloads
		WHERE project_id = $1::uuid AND name = $2 AND status <> 'deleting'
		-- The same name can be in several environments (#616): Production first.
		ORDER BY (SELECT isolated FROM environments e WHERE e.id = environment_id), created_at
		LIMIT 1`, projectID, name,
	).Scan(
		&workload.ID, &workload.OrganizationID, &workload.ProjectID, &workload.EnvironmentID, &workload.Name,
		&workload.Runtime, &workload.ImageOrSource, &environmentText, &workload.CPUShares,
		&workload.MemoryLimitMB, &workload.Domain, &workload.Status,
		&workload.DesiredGeneration, &workload.ObservedGeneration, &workload.HostPort, &workload.ContainerPort,
		&workload.AssignedNodeID, &workload.ContainerID, &workload.LastError, &workload.DesiredAction,
		&workload.SourceKind, &workload.GitURL, &workload.GitRef, &workload.DockerfilePath, &workload.LatestBuildID,
		&workload.ReplicaCount, &workload.ScheduleStrategy, &workload.RequireKVM, &workload.PreferredZone,
		&affinityText, &antiText, &workload.IsolationMode, &workload.ExecutionRuntime,
		&workload.StackID, &workload.ComposeService, &workload.ComposeSpecJSON,
		&workload.UpdateStrategy, &workload.MaxSurge, &workload.MaxUnavailable, &probeRaw,
		&mountsRaw, &workload.VolumePendingOpJSON, &workload.VolumeBackupsJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workload{}, fmt.Errorf("workload not found")
	}
	if err != nil {
		return Workload{}, err
	}
	env, envErr := decodeEnvironmentJSON(environmentText)
	if envErr != nil {
		return Workload{}, envErr
	}
	workload.Environment = env
	workload.AffinityLabels = decodeLabels([]byte(affinityText))
	workload.AntiAffinityLabels = decodeLabels([]byte(antiText))
	workload.UpdateStrategy, workload.MaxSurge, workload.MaxUnavailable =
		NormalizeUpdateStrategy(workload.UpdateStrategy, workload.MaxSurge, workload.MaxUnavailable)
	if decoded, err := DecodeProbeSpec(probeRaw); err == nil {
		workload.ProbeSpec = decoded
	}
	if mounts, err := DecodeVolumeMounts(mountsRaw); err == nil {
		workload.VolumeMounts = mounts
	}
	workload.Ready = workload.Status == "running"
	return workload, tx.Commit(ctx)
}
