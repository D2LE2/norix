package db

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/scheduler"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// workloadNetworkSQL is the Docker network of an app of a stack. Empty: the network of its project.
// environmentNetworkSQL is the Docker network of the environment e (#616). Empty: the one of the
// project, that the agent knows. Production and the environments older than migration 59 have it.
const environmentNetworkSQL = `CASE WHEN e.isolated
	THEN 'norix-p-' || replace(e.project_id::text, '-', '') || '-' || substr(replace(e.id::text, '-', ''), 1, 12) ELSE '' END`

const workloadNetworkSQL = `CASE
		         WHEN w.stack_id IS NULL THEN (SELECT ` + environmentNetworkSQL + ` FROM environments e WHERE e.id = w.environment_id)
		         ELSE 'norix-stack-' || substr(replace(w.stack_id::text, '-', ''), 1, 12)
		       END`

type DesiredWorkload struct {
	ID                  string
	ProjectID           string
	Name                string
	Image               string
	Environment         map[string]string
	CPUShares           int32
	MemoryLimitMB       int64
	HostPort            int32
	ContainerPort       int32
	DesiredGeneration   int64
	Action              string
	Runtime             string
	NetworkName         string
	NetworkAlias        string
	UpdateStrategy      string
	SurgeHostPort       int32
	ReadinessPath       string
	ProbeSpecJSON       string
	WorkloadID          string
	VolumeMountsJSON    string
	VolumePendingOpJSON string
	// KeepContainer: with Action "stop", keep the stopped container for a later start.
	KeepContainer bool
	// Identity: the container has a token of its own (#491).
	Identity bool
	// IdleSeconds: it stops after this time without visits. 0: always on (#357).
	IdleSeconds int32
	Wake        int64
}

type ObservedWorkload struct {
	ID                 string
	Status             string
	ContainerID        string
	ObservedGeneration int64
	Message            string
	HostPort           int32
	LogLines           []string
	Ready              bool
	ProbeStatusJSON    string
	Idle               *ObservedIdle
}

type Deployment struct {
	ID       string
	Status   string
	HostPort int32
	NodeID   string
}

func GetWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (Workload, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Workload{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Workload{}, err
	}
	workload, err := scanWorkload(ctx, tx, `
		SELECT id::text, organization_id::text, project_id::text, environment_id::text, name, runtime, image_or_source, env_vars::text,
		       cpu_shares, memory_limit_mb, COALESCE(domain, ''), status,
		       desired_generation, observed_generation, COALESCE(host_port, 0), container_port,
		       COALESCE(assigned_node_id::text, ''), container_id, last_error, desired_action,
		       source_kind, git_url, git_ref, dockerfile_path, COALESCE(latest_build_id::text, ''),
		       replica_count, schedule_strategy, require_kvm, preferred_zone, affinity_labels::text, anti_affinity_labels::text,
		       COALESCE(isolation_mode, 'container'), COALESCE(execution_runtime, 'docker'),
		       COALESCE(stack_id::text, ''), COALESCE(compose_service, ''), COALESCE(compose_spec::text, '{}')
		FROM workloads WHERE id = $1::uuid`, workloadID)
	if err != nil {
		return Workload{}, err
	}
	return workload, tx.Commit(ctx)
}

func scanWorkload(ctx context.Context, tx pgx.Tx, query string, args ...any) (Workload, error) {
	var workload Workload
	var environmentText string
	var assignedNode string
	var affinityText, antiAffinityText string
	err := tx.QueryRow(ctx, query, args...).Scan(
		&workload.ID, &workload.OrganizationID, &workload.ProjectID, &workload.EnvironmentID, &workload.Name, &workload.Runtime,
		&workload.ImageOrSource, &environmentText, &workload.CPUShares, &workload.MemoryLimitMB,
		&workload.Domain, &workload.Status, &workload.DesiredGeneration, &workload.ObservedGeneration,
		&workload.HostPort, &workload.ContainerPort, &assignedNode, &workload.ContainerID,
		&workload.LastError, &workload.DesiredAction,
		&workload.SourceKind, &workload.GitURL, &workload.GitRef, &workload.DockerfilePath, &workload.LatestBuildID,
		&workload.ReplicaCount, &workload.ScheduleStrategy, &workload.RequireKVM, &workload.PreferredZone,
		&affinityText, &antiAffinityText, &workload.IsolationMode, &workload.ExecutionRuntime,
		&workload.StackID, &workload.ComposeService, &workload.ComposeSpecJSON,
	)
	if err != nil {
		return Workload{}, fmt.Errorf("get workload: %w", err)
	}
	env, envErr := decodeEnvironmentJSON(environmentText)
	if envErr != nil {
		return Workload{}, envErr
	}
	teamID, teamErr := TeamIDForProjectTx(ctx, tx, workload.OrganizationID, workload.ProjectID)
	if teamErr != nil {
		return Workload{}, teamErr
	}
	resolved, resolveErr := ResolveWorkloadEnv(ctx, tx, ResolveWorkloadEnvInput{
		OrganizationID: workload.OrganizationID,
		TeamID:         teamID,
		ProjectID:      workload.ProjectID,
		EnvironmentID:  workload.EnvironmentID,
		WorkloadID:     workload.ID,
		WorkloadEnv:    env,
	})
	workload.OwnEnvironment = env
	var unreadable *VariablesError
	if errors.As(resolveErr, &unreadable) {
		// The page of the application has to open, so that somebody can correct the variable.
		workload.VariablesError = unreadable
		resolved = env
	} else if resolveErr != nil {
		return Workload{}, resolveErr
	}
	workload.Environment = resolved
	workload.AssignedNodeID = assignedNode
	workload.AffinityLabels = decodeLabels([]byte(affinityText))
	workload.AntiAffinityLabels = decodeLabels([]byte(antiAffinityText))
	if workload.ReplicaCount <= 0 {
		workload.ReplicaCount = 1
	}
	if workload.ScheduleStrategy == "" {
		workload.ScheduleStrategy = "spread"
	}
	if RequireKVMForIsolation(workload.IsolationMode) {
		workload.RequireKVM = true
	}
	var probeRaw, mountsRaw, pendingRaw, backupsRaw string
	_ = tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(update_strategy, ''), 'rolling'),
		       COALESCE(max_surge, 1), COALESCE(max_unavailable, 0),
		       COALESCE(probe_spec::text, '{}'),
		       COALESCE(volume_mounts::text, '[]'),
		       `+volumePendingSQL("workloads")+`,
		       `+volumeBackupsSQL("workloads")+`
		FROM workloads WHERE id = $1::uuid`, workload.ID).Scan(
		&workload.UpdateStrategy, &workload.MaxSurge, &workload.MaxUnavailable, &probeRaw,
		&mountsRaw, &pendingRaw, &backupsRaw,
	)
	workload.UpdateStrategy, workload.MaxSurge, workload.MaxUnavailable =
		NormalizeUpdateStrategy(workload.UpdateStrategy, workload.MaxSurge, workload.MaxUnavailable)
	_ = tx.QueryRow(ctx, `SELECT COALESCE(preferred_host_port, 0) FROM workloads WHERE id = $1::uuid`, workload.ID).Scan(&workload.PreferredHostPort)
	spec, _ := DecodeProbeSpec(probeRaw)
	workload.ProbeSpec = spec
	if mounts, err := DecodeVolumeMounts(mountsRaw); err == nil {
		workload.VolumeMounts = mounts
	}
	workload.VolumePendingOpJSON = pendingRaw
	workload.VolumeBackupsJSON = backupsRaw
	var ready bool
	var probeStatus string
	_ = tx.QueryRow(ctx, `
		SELECT ready, COALESCE(probe_status::text, '{}')
		FROM workload_replicas WHERE workload_id = $1::uuid AND replica_index = 0`, workload.ID).Scan(&ready, &probeStatus)
	workload.Ready = ready
	workload.ProbeStatusJSON = probeStatus
	return workload, nil
}

func PickOnlineNode(ctx context.Context, pool *pgxpool.Pool, tenantID string) (Node, error) {
	return PickScheduledNode(ctx, pool, tenantID, scheduler.Request{
		MemoryLimitMB: 512,
		Strategy:      "spread",
		PreferRemote:  true,
	})
}

// ReclaimDesiredWorkloads reschedules replicas stuck on offline/draining nodes onto healthy ones.
func ReclaimDesiredWorkloads(ctx context.Context, pool *pgxpool.Pool, organizationID, onlineNodeID string) (int64, error) {
	_ = onlineNodeID
	return RescheduleOrphanReplicas(ctx, pool, organizationID)
}

func DeployWorkload(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, nodeID string, hostPort, containerPort int32, actor AuditActor) (Deployment, Workload, error) {
	_ = nodeID
	_ = hostPort
	return DeployWorkloadReplicas(ctx, pool, tenantID, workloadID, containerPort, actor)
}

type variablesProblem struct{ workloadID, replicaID, reason string }

func (p variablesProblem) save(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `
		UPDATE workloads SET last_error = $2, updated_at = NOW()
		WHERE id = $1::uuid AND last_error IS DISTINCT FROM $2`, p.workloadID, p.reason); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE workload_replicas SET last_error = $2, updated_at = NOW()
		WHERE id = $1::uuid AND last_error IS DISTINCT FROM $2`, p.replicaID, p.reason)
	return err
}

func ListDesiredWorkloadsForNode(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string) ([]DesiredWorkload, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT wr.id::text, w.project_id::text,
		       CASE WHEN wr.replica_index = 0 THEN w.name ELSE w.name || '-r' || wr.replica_index::text END,
		       w.image_or_source, w.env_vars::text, COALESCE(p.team_id::text, ''),
		       w.cpu_shares, w.memory_limit_mb, COALESCE(wr.host_port, 0), wr.container_port,
		       wr.desired_generation,
		       -- A stopped replica is listed only for a pending volume op: do not wake it up.
		       CASE WHEN w.status = 'deleting' OR (wr.desired_action = 'none' AND wr.status = 'stopped')
		            THEN 'stop' ELSE wr.desired_action END,
		       -- Stop keeps the container. Delete and drain must leave nothing on the node (#315).
		       w.status <> 'deleting' AND NOT n.draining,
		       COALESCE(NULLIF(w.runtime, ''), 'container'),
		       `+workloadNetworkSQL+`,
		       COALESCE(NULLIF(w.compose_service, ''), ''),
		       -- Two containers cannot share a volume or a port that the user chose (#517).
		       CASE WHEN jsonb_array_length(COALESCE(w.volume_mounts, '[]'::jsonb)) > 0
		              OR (wr.replica_index = 0 AND COALESCE(w.preferred_host_port, 0) > 0) THEN 'recreate'
		            ELSE COALESCE(NULLIF(w.update_strategy, ''), 'rolling') END,
		       COALESCE(wr.surge_host_port, 0),
		       COALESCE(w.max_surge, 1),
		       COALESCE(w.probe_spec::text, '{}'),
		       w.id::text,
		       COALESCE(w.volume_mounts::text, '[]'),
		       COALESCE(w.volume_pending_op::text, ''),
		       COALESCE(w.environment_id::text, ''),
		       w.identity_audience <> '',
		       CASE WHEN `+idleBlockedSQL+` = '' THEN w.idle_seconds ELSE 0 END, w.wake_order
		FROM workload_replicas wr
		JOIN workloads w ON w.id = wr.workload_id
		JOIN projects p ON p.id = w.project_id AND p.organization_id = w.organization_id
		JOIN nodes n ON n.id = wr.assigned_node_id
		WHERE wr.assigned_node_id = $1::uuid
		  AND (
			-- Explicit mutate intents.
			wr.desired_action IN ('run', 'stop')
			-- Self-heal: keep ensuring containers that should already be up
			-- (covers host restarts / accidental docker rm while action=none).
			OR (wr.desired_action = 'none' AND wr.status IN ('running', 'deploying', 'unready'))
			-- The delete of a volume must reach the agent even when settled.
			OR w.volume_pending_op IS NOT NULL
		  )
		  AND (
			wr.desired_action = 'stop'
			OR w.volume_pending_op IS NOT NULL
			OR (
				w.image_or_source <> ''
				AND w.image_or_source <> 'pending-build'
				AND w.status NOT IN ('building', 'pending')
			)
		  )
		  -- An app that starts while its data is being replaced would see half of it (#484).
		  AND NOT EXISTS (
			SELECT 1 FROM volume_operations o WHERE o.workload_id = w.id AND o.kind = 'restore' AND NOT o.new_volume
			  -- Until it saves the data that is there, the app still has to stop.
			  AND (o.status IN ('pending', 'running') OR o.status = 'waiting' AND o.safety_id IS NOT NULL)
		  )
		  -- The first start of a service of the catalog waits for its database (CreateDatabaseForApp). Without it,
		  -- some of them end, and that is a failed deploy. Not forever: then the app says what it misses (#798).
		  AND NOT (wr.desired_action = 'run' AND wr.container_id = '' AND EXISTS (
			SELECT 1 FROM managed_databases d WHERE d.project_id = w.project_id AND d.node_id = wr.assigned_node_id
			  AND d.name = w.name || '-db' AND d.status = 'provisioning' AND d.created_at > NOW() - INTERVAL '10 minutes'
		  ))
		ORDER BY wr.updated_at`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list desired workloads: %w", err)
	}
	// Materialize the full result set before any nested tx queries.
	// pgx returns "conn busy" if ResolveWorkloadEnv (or TeamIDForProjectTx) runs
	// while this Rows cursor is still open on the same connection.
	type desiredRow struct {
		item          DesiredWorkload
		envText       string
		projectTeamID string
		maxSurge      int32
		probeRaw      string
		environmentID string
	}
	pending := make([]desiredRow, 0)
	for rows.Next() {
		var row desiredRow
		if err := rows.Scan(
			&row.item.ID, &row.item.ProjectID, &row.item.Name, &row.item.Image, &row.envText, &row.projectTeamID,
			&row.item.CPUShares, &row.item.MemoryLimitMB, &row.item.HostPort, &row.item.ContainerPort,
			&row.item.DesiredGeneration, &row.item.Action, &row.item.KeepContainer, &row.item.Runtime,
			&row.item.NetworkName, &row.item.NetworkAlias, &row.item.UpdateStrategy, &row.item.SurgeHostPort, &row.maxSurge,
			&row.probeRaw, &row.item.WorkloadID, &row.item.VolumeMountsJSON, &row.item.VolumePendingOpJSON,
			&row.environmentID, &row.item.Identity, &row.item.IdleSeconds, &row.item.Wake,
		); err != nil {
			rows.Close()
			return nil, err
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	result := make([]DesiredWorkload, 0, len(pending))
	waiting := make([]variablesProblem, 0)
	type surgeNeed struct {
		replicaID string
		idx       int
	}
	needsSurge := make([]surgeNeed, 0)
	for _, row := range pending {
		item := row.item
		env, envErr := decodeEnvironmentJSON(row.envText)
		if envErr != nil {
			// Wrong secrets key must not break WatchDesired for the whole node.
			env = map[string]string{}
		}
		teamID := row.projectTeamID
		if teamID == "" {
			var teamErr error
			teamID, teamErr = TeamIDForProjectTx(ctx, tx, organizationID, item.ProjectID)
			if teamErr != nil {
				return nil, teamErr
			}
		}
		resolved, resolveErr := ResolveWorkloadEnv(ctx, tx, ResolveWorkloadEnvInput{
			OrganizationID: organizationID,
			TeamID:         teamID,
			ProjectID:      item.ProjectID,
			EnvironmentID:  row.environmentID,
			WorkloadID:     item.WorkloadID,
			WorkloadEnv:    env,
		})
		var unreadable *VariablesError
		if errors.As(resolveErr, &unreadable) {
			// Only this application waits: the other ones on the node still get their changes (#353).
			if item.Action == "run" {
				waiting = append(waiting, variablesProblem{item.WorkloadID, item.ID, unreadable.Error()})
				continue
			}
			resolved = env
		} else if resolveErr != nil {
			return nil, fmt.Errorf("list desired workloads: %w", resolveErr)
		}
		if item.Action != "stop" {
			// What already runs is only here to start it again if somebody removed it: an old value is good.
			age := secretValueAge
			if item.Action == "none" {
				age = anySecretAge
			}
			filled, _, fillErr := fillExternalSecrets(ctx, pool, tx, organizationID, item.ProjectID, resolved, age, tellNode(nodeID))
			if errors.As(fillErr, &unreadable) && item.Action == "run" {
				waiting = append(waiting, variablesProblem{item.WorkloadID, item.ID, unreadable.Error()})
			}
			if errors.Is(fillErr, errSecretsOnTheirWay) || errors.As(fillErr, &unreadable) {
				continue // the node leaves it as it is, and does not start it without them
			}
			if fillErr != nil {
				return nil, fmt.Errorf("list desired workloads: %w", fillErr)
			}
			resolved = filled
		}
		if item.Identity {
			resolved = maps.Clone(resolved)
			if resolved == nil {
				resolved = map[string]string{}
			}
			resolved["NORIX_IDENTITY_TOKEN_FILE"] = IdentityFile
		}
		item.Environment = resolved
		maxSurge := row.maxSurge
		item.UpdateStrategy, maxSurge, _ = NormalizeUpdateStrategy(item.UpdateStrategy, maxSurge, 0)
		spec, _ := DecodeProbeSpec(row.probeRaw)
		item.ProbeSpecJSON = ProbeSpecJSON(spec)
		item.ReadinessPath = "/"
		if spec.Readiness.Type == "http" && strings.TrimSpace(spec.Readiness.Path) != "" {
			item.ReadinessPath = spec.Readiness.Path
		} else if spec.Readiness.Type == "tcp" || spec.Readiness.Type == "none" {
			item.ReadinessPath = ""
		}
		if item.UpdateStrategy == "rolling" && item.Action == "run" && maxSurge > 0 && item.SurgeHostPort <= 0 {
			needsSurge = append(needsSurge, surgeNeed{replicaID: item.ID, idx: len(result)})
		}
		result = append(result, item)
	}
	// Migrate pre-#239 publish ports (e.g. 18080) so agents stop binding lab/CP ports (#243).
	for i := range result {
		// Moving the port means action=run, which would revive a replica being stopped.
		if result[i].Action == "stop" || !HostPortNeedsRealloc(result[i].HostPort) {
			continue
		}
		port, allocErr := allocateHostPort(ctx, tx)
		if allocErr != nil {
			return nil, allocErr
		}
		var nextGen int64
		if err := tx.QueryRow(ctx, `
			UPDATE workload_replicas SET
				host_port = $2,
				desired_generation = desired_generation + 1,
				desired_action = 'run',
				status = 'deploying',
				last_error = '',
				updated_at = NOW()
			WHERE id = $1::uuid
			RETURNING desired_generation`, result[i].ID, port).Scan(&nextGen); err != nil {
			return nil, err
		}
		if result[i].WorkloadID != "" {
			_ = syncParentFromPrimary(ctx, tx, result[i].WorkloadID)
		}
		result[i].HostPort = port
		result[i].DesiredGeneration = nextGen
		result[i].Action = "run"
	}
	for _, need := range needsSurge {
		port, allocErr := allocateHostPort(ctx, tx)
		if allocErr != nil {
			return nil, allocErr
		}
		// The heartbeat and the long poll ask at the same time: the first one decides the port.
		if err := tx.QueryRow(ctx, `
			UPDATE workload_replicas SET
				surge_host_port = CASE WHEN surge_host_port > 0 THEN surge_host_port ELSE $2 END,
				updated_at = NOW()
			WHERE id = $1::uuid
			RETURNING surge_host_port`, need.replicaID, port).Scan(&port); err != nil {
			return nil, err
		}
		result[need.idx].SurgeHostPort = port
	}
	leftovers, err := listLeftoversForNode(ctx, tx, nodeID)
	if err != nil {
		return nil, err
	}
	result = append(result, leftovers...)
	// Last: these locks must not be held while the function waits for a port.
	for _, problem := range waiting {
		if err := problem.save(ctx, tx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// ApplyObservedWorkloads saves what nodeID says about its replicas.
func ApplyObservedWorkloads(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string, observed []ObservedWorkload) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return err
	}
	ids := make([]string, 0, len(observed))
	for _, item := range observed {
		ids = append(ids, item.ID)
	}
	if err := lockReportedWorkloads(ctx, tx, ids); err != nil {
		return err
	}
	failedWorkloadIDs := make([]string, 0)
	edgeRefreshWorkloadIDs := make(map[string]struct{})
	type volumeDelete struct{ workloadID, opID, status string }
	var volumeDeletes []volumeDelete
	for _, item := range observed {
		if leftover, err := reportOfLeftover(ctx, tx, nodeID, item); err != nil {
			return err
		} else if leftover {
			continue
		}
		status := strings.TrimSpace(item.Status)
		if status == "" {
			status = "deploying"
		}
		var prevHostPort int32
		var prevReady, prevStarted, starting bool
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(host_port, 0), ready, container_id <> '', desired_action = 'run' AND desired_generation > $2
			FROM workload_replicas WHERE id = $1::uuid`,
			item.ID, item.ObservedGeneration).Scan(&prevHostPort, &prevReady, &prevStarted, &starting)
		if starting && status == "stopped" && item.ContainerID == "" {
			// The node removed an earlier copy, and the replica has come back since. As the state of the new
			// copy, it would make the other node remove the only one that works (#587).
			continue
		}
		var workloadID string
		probeStatus := strings.TrimSpace(item.ProbeStatusJSON)
		if probeStatus == "" {
			probeStatus = "{}"
		}
		ready := true
		switch status {
		case "running":
			// Only trust Ready when the agent sent probe_status_json (proto3 bool defaults false).
			if probeStatus != "{}" && (!item.Ready || strings.Contains(probeStatus, `"readiness":"fail"`)) {
				status = "unready"
				ready = false
			}
		case "unready":
			ready = false
		case "failed":
			// After a failed update, the previous container is still the one that answers (#372).
			ready = item.Ready && item.ContainerID != ""
		case "deploying":
			// The old container works until the new one is ready.
			ready = prevReady
		case "stopped":
			ready = false
		}
		err := tx.QueryRow(ctx, `
			UPDATE workload_replicas SET
				-- An ack counts only for the generation it served: the "stopped" of an earlier
				-- Stop (container kept) must not complete a later Delete (#315, I4).
				status = CASE WHEN status = 'deleting' AND $2 = 'stopped' AND $3 <> desired_generation THEN status ELSE $2 END,
				observed_generation = $3,
				container_id = CASE
					WHEN $2 = 'stopped' THEN COALESCE($4, '')
					ELSE COALESCE(NULLIF($4, ''), container_id)
				END,
				host_port = CASE WHEN $5 > 0 THEN $5 ELSE host_port END,
				-- The replaced container keeps its port until the proxy stops using it.
				previous_host_port = CASE WHEN $5 > 0 AND $5 <> host_port THEN host_port ELSE previous_host_port END,
				previous_port_until = CASE WHEN $5 > 0 AND $5 <> host_port THEN NOW() + INTERVAL '5 minutes' ELSE previous_port_until END,
				surge_host_port = CASE
					WHEN $2 IN ('running', 'unready') AND $3 >= desired_generation THEN NULL
					-- In use now, also when another deploy is already waiting (#548).
					WHEN surge_host_port = $5 THEN NULL
					ELSE surge_host_port
				END,
				ready = $7,
				probe_status = $8::jsonb,
				last_error = COALESCE($6, ''),
				updated_at = NOW(),
				desired_action = CASE
					WHEN $2 IN ('running', 'unready', 'stopped', 'failed') AND desired_action = 'run' AND $3 >= desired_generation THEN 'none'
					WHEN $2 = 'stopped' AND desired_action = 'stop' AND $3 = desired_generation THEN 'none'
					ELSE desired_action
				END
			WHERE id = $1::uuid
			RETURNING workload_id::text`,
			item.ID, status, item.ObservedGeneration, item.ContainerID, item.HostPort, item.Message, ready, probeStatus,
		).Scan(&workloadID)
		if err == pgx.ErrNoRows {
			// Back-compat: observed id may still be the parent workload id.
			var tag pgconn.CommandTag
			tag, err = tx.Exec(ctx, `
				UPDATE workloads SET
					status = $2,
					observed_generation = $3,
					container_id = COALESCE(NULLIF($4, ''), container_id),
					host_port = CASE WHEN $5 > 0 THEN $5 ELSE host_port END,
					last_error = COALESCE($6, ''),
					updated_at = NOW(),
					desired_action = CASE
						WHEN $2 IN ('running', 'stopped', 'failed') AND desired_action = 'run' AND $3 >= desired_generation THEN 'none'
						WHEN $2 = 'stopped' AND desired_action = 'stop' THEN 'none'
						ELSE desired_action
					END
				-- Only the node that has it: the others also know its id (#678).
				WHERE id = $1::uuid AND $7 IN (SELECT assigned_node_id::text FROM workload_replicas WHERE workload_id = $1::uuid AND replica_index = 0
					UNION SELECT assigned_node_id::text FROM workloads WHERE id = $1::uuid)`,
				item.ID, status, item.ObservedGeneration, item.ContainerID, item.HostPort, item.Message, nodeID,
			)
			if err != nil {
				return fmt.Errorf("apply observed %s: %w", item.ID, err)
			}
			// Deleted while the agent worked. Its report must not reject the ones of the other applications.
			if tag.RowsAffected() == 0 {
				continue
			}
			workloadID = item.ID
			_, _ = tx.Exec(ctx, `
				UPDATE workload_replicas SET
					status = $2,
					observed_generation = $3,
					container_id = COALESCE(NULLIF($4, ''), container_id),
					host_port = CASE WHEN $5 > 0 THEN $5 ELSE host_port END,
					last_error = COALESCE($6, ''),
					desired_action = CASE
						WHEN $2 IN ('running', 'stopped', 'failed') AND desired_action = 'run' AND $3 >= desired_generation THEN 'none'
						WHEN $2 = 'stopped' AND desired_action = 'stop' THEN 'none'
						ELSE desired_action
					END,
					updated_at = NOW()
				WHERE workload_id = $1::uuid AND replica_index = 0`,
				item.ID, status, item.ObservedGeneration, item.ContainerID, item.HostPort, item.Message,
			)
		} else if err != nil {
			return fmt.Errorf("apply observed replica %s: %w", item.ID, err)
		} else if err := syncParentFromPrimary(ctx, tx, workloadID); err != nil {
			return err
		}
		if workloadID != "" {
			if err := saveObservedIdle(ctx, tx, organizationID, workloadID, item.Idle); err != nil {
				return fmt.Errorf("save the state of an app that stops without visits: %w", err)
			}
		}
		if item.HostPort > 0 && prevHostPort > 0 && item.HostPort != prevHostPort && workloadID != "" {
			edgeRefreshWorkloadIDs[workloadID] = struct{}{}
		}
		if workloadID != "" && (ready != prevReady || (item.ContainerID != "") != prevStarted) {
			edgeRefreshWorkloadIDs[workloadID] = struct{}{}
		}
		if status == "running" || status == "failed" || status == "stopped" || status == "unready" {
			_, _ = tx.Exec(ctx, `
				UPDATE deployments SET status = $2, updated_at = NOW()
				WHERE id = (
					SELECT id FROM deployments WHERE workload_id = $1::uuid ORDER BY created_at DESC LIMIT 1
				)`, workloadID, status)
		}
		if status == "failed" && workloadID != "" {
			failedWorkloadIDs = append(failedWorkloadIDs, workloadID)
		}
		var lines []string
		for _, line := range item.LogLines {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, truncate(line, 4000))
			}
		}
		if len(lines) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO workload_logs (organization_id, workload_id, line)
				SELECT $1::uuid, $2::uuid, line FROM unnest($3::text[]) WITH ORDINALITY AS l (line, place) ORDER BY place`,
				organizationID, workloadID, lines); err != nil {
				return fmt.Errorf("insert log: %w", err)
			}
			_, _ = tx.Exec(ctx, `
				DELETE FROM workload_logs
				WHERE workload_id = $1::uuid
				  AND id < COALESCE((
					SELECT id FROM workload_logs WHERE workload_id = $1::uuid ORDER BY id DESC OFFSET GREATEST($2::int - 1, 0) LIMIT 1
				  ), 0)`, workloadID, WorkloadLogMaxLines())
		}
		if workloadID != "" {
			if opID, status, _, ok := parseVolumeOpMessage(item.Message); ok {
				volumeDeletes = append(volumeDeletes, volumeDelete{workloadID, opID, status})
			}
		}
	}
	if len(edgeRefreshWorkloadIDs) > 0 {
		tag, err := tx.Exec(ctx, `
			UPDATE domain_routes SET status = 'provisioning', updated_at = NOW()
			WHERE workload_id = ANY($1::uuid[]) AND status IN ('active', 'failed', 'pending', 'provisioning')`,
			slices.Collect(maps.Keys(edgeRefreshWorkloadIDs)))
		if err != nil {
			return fmt.Errorf("refresh the domains: %w", err)
		}
		if tag.RowsAffected() > 0 {
			if _, err := nextEdgeGeneration(ctx, tx, organizationID, "the replicas behind a domain changed"); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, item := range volumeDeletes {
		_ = applyVolumeDelete(ctx, pool, organizationID, item.workloadID, item.opID, item.status)
	}
	_, _ = PurgeDeletingWorkloads(ctx, pool, organizationID)
	if AutoRollbackEnabled() {
		for _, workloadID := range failedWorkloadIDs {
			prev, err := PreviousReleaseForAutoRollback(ctx, pool, organizationID, workloadID)
			if err != nil {
				continue
			}
			_, _, _, _ = RollbackWorkloadToRelease(ctx, pool, organizationID, prev.ID, AuditActor{}, "auto-rollback")
		}
	}
	return nil
}

// parseVolumeOpMessage parses agent reports: norix-volume-op:<id>:<done|failed>:<detail>
// The token may appear anywhere in the message (often after "; ").
func parseVolumeOpMessage(message string) (opID, status, detail string, ok bool) {
	const prefix = "norix-volume-op:"
	message = strings.TrimSpace(message)
	idx := strings.Index(message, prefix)
	if idx < 0 {
		return "", "", "", false
	}
	payload := message[idx+len(prefix):]
	// Stop at next "; " segment if the agent appended more status text.
	if cut := strings.Index(payload, ";"); cut >= 0 {
		payload = payload[:cut]
	}
	parts := strings.SplitN(payload, ":", 3)
	if len(parts) < 2 {
		return "", "", "", false
	}
	opID = strings.TrimSpace(parts[0])
	status = strings.ToLower(strings.TrimSpace(parts[1]))
	if len(parts) == 3 {
		detail = strings.TrimSpace(parts[2])
	}
	if opID == "" || (status != "done" && status != "failed") {
		return "", "", "", false
	}
	return opID, status, detail, true
}

func ListWorkloadLogs(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string, tail int32) ([]string, error) {
	if tail <= 0 || tail > 500 {
		tail = 100
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT line FROM (
			SELECT line, id FROM workload_logs
			WHERE workload_id = $1::uuid
			ORDER BY id DESC
			LIMIT $2
		) recent ORDER BY id`, workloadID, tail)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := make([]string, 0)
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
