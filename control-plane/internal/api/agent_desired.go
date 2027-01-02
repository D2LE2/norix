package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

// desiredSnapshot is the apply payload shared by Heartbeat and WatchDesired (#44).
type desiredSnapshot struct {
	Workloads        []*paasv1.DesiredWorkload
	Builds           []*paasv1.DesiredBuild
	Edge             *paasv1.DesiredEdgePlan
	Network          *paasv1.DesiredNetworkPlan
	Wasm             *paasv1.DesiredWasmPlan
	AgentVersion     string
	ManagedDatabases []*paasv1.DesiredManagedDatabase
	VolumeOperations []*paasv1.DesiredVolumeOperation
	ComposeStacks    []*paasv1.DesiredComposeStack
	JobRuns          *paasv1.DesiredJobRuns
	Fingerprint      string
}

func loadDesiredSnapshot(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string, desiredAgentVersion string) (desiredSnapshot, error) {
	var out desiredSnapshot
	desired, err := db.ListDesiredWorkloadsForNode(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired workloads: %w", err)
	}
	out.Workloads = make([]*paasv1.DesiredWorkload, 0, len(desired))
	for _, item := range desired {
		out.Workloads = append(out.Workloads, desiredWorkloadToProto(item))
	}
	builds, err := db.ListDesiredBuildsForNode(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired builds: %w", err)
	}
	out.Builds = make([]*paasv1.DesiredBuild, 0, len(builds))
	for _, item := range builds {
		out.Builds = append(out.Builds, &paasv1.DesiredBuild{
			Id: item.ID, WorkloadId: item.WorkloadID, GitUrl: item.GitURL, GitRef: item.GitRef,
			DockerfilePath: item.DockerfilePath, ImageTag: item.ImageTag, BuildArgs: item.BuildArgs,
			Registry: item.Registry, SshPrivateKey: item.SSHPrivateKey, SshKnownHost: item.SSHKnownHost, AsksGitToken: item.AsksGitToken,
		})
	}
	edgePlan, err := db.GetDesiredEdgePlan(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("desired edge plan: %w", err)
	}
	if edgePlan.Generation > 0 && len(edgePlan.Routes) > 0 {
		routes := make([]*paasv1.DesiredEdgeRoute, 0, len(edgePlan.Routes))
		for _, route := range edgePlan.Routes {
			routes = append(routes, &paasv1.DesiredEdgeRoute{
				DomainId: route.DomainID, Hostname: route.Hostname, Upstream: route.Upstream, Upstreams: route.Upstreams,
				TlsMode: route.TLSMode, EdgeGeneration: route.EdgeGeneration, Action: route.Action,
			})
		}
		out.Edge = &paasv1.DesiredEdgePlan{
			Generation: edgePlan.Generation, Routes: routes,
			AcmeCa: edgePlan.ACMECA, CaddyAdminUrl: edgePlan.CaddyAdminURL,
		}
	}
	networkPlan, err := db.GetDesiredNetworkPlan(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("desired network plan: %w", err)
	}
	if networkPlan.Generation > 0 {
		out.Network = desiredNetworkToProto(networkPlan)
	}
	wasmFns, err := db.ListWasmFunctions(ctx, pool, organizationID, "")
	if err != nil {
		return out, fmt.Errorf("list wasm functions: %w", err)
	}
	if len(wasmFns) > 0 {
		fns := make([]*paasv1.DesiredWasmFunction, 0, len(wasmFns))
		for _, fn := range wasmFns {
			fns = append(fns, &paasv1.DesiredWasmFunction{
				Id: fn.ID, ProjectId: fn.ProjectID, Name: fn.Name, ImageRef: fn.ImageRef,
				FuelLimit: fn.FuelLimit, MemoryLimitMb: fn.MemoryLimitMB,
				ListenPort: fn.ListenPort, Hostname: fn.Hostname,
			})
		}
		// Stable generation for fingerprinting (Heartbeat historically used wall-clock).
		out.Wasm = &paasv1.DesiredWasmPlan{
			Generation: wasmContentGeneration(fns),
			Functions:  fns,
		}
	}
	out.AgentVersion = strings.TrimSpace(desiredAgentVersion)
	desiredDBs, err := db.ListDesiredManagedDatabasesForNode(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired managed databases: %w", err)
	}
	out.ManagedDatabases = make([]*paasv1.DesiredManagedDatabase, 0, len(desiredDBs))
	for _, item := range desiredDBs {
		var replication *paasv1.DesiredReplication
		if r := item.Replication; r != nil {
			replication = &paasv1.DesiredReplication{
				Role: r.Role, Generation: r.Generation, Host: r.Host, Port: r.Port, Password: r.Password,
				Certificate: r.Certificate, PrivateKey: r.PrivateKey, Slot: r.Slot, Image: r.Image, RequiredLsn: r.RequiredLSN,
			}
		}
		out.ManagedDatabases = append(out.ManagedDatabases, &paasv1.DesiredManagedDatabase{
			Replication: replication,
			Id:          item.ID, ProjectId: item.ProjectID, Name: item.Name, Engine: item.Engine,
			Image: item.Image, EnvVars: item.EnvVars, Command: item.Command,
			HostPort: item.HostPort, ContainerPort: item.ContainerPort,
			VolumeName: item.VolumeName, VolumeMountPath: item.VolumeMountPath, Action: item.Action,
			Operation: item.Operation, OperationId: item.OperationID, BackupFile: item.BackupFile,
			TransferUrl: item.TransferURL, TransferError: item.TransferError,
			DeleteBackupFiles: item.DeleteBackupFiles, NetworkName: item.NetworkName, MemoryLimitMb: item.MemoryLimitMB,
		})
	}
	if _, err := db.ClaimComposeStacksForNode(ctx, pool, organizationID, nodeID); err != nil {
		return out, fmt.Errorf("claim compose stacks: %w", err)
	}
	stacks, err := db.ListDesiredComposeStacksForNode(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired compose stacks: %w", err)
	}
	out.ComposeStacks = make([]*paasv1.DesiredComposeStack, 0, len(stacks))
	for _, stack := range stacks {
		out.ComposeStacks = append(out.ComposeStacks, &paasv1.DesiredComposeStack{
			Id: stack.ID, ProjectId: stack.ProjectID, Name: stack.Name, GitUrl: stack.GitURL, GitRef: stack.GitRef,
			ComposePath: stack.ComposePath, ComposeProject: stack.ComposeProject(),
			Action: stack.DesiredAction, Generation: stack.DesiredGeneration,
			PublicServices: stack.PublicServices, Env: stack.Env, Domains: stack.Domains,
			PurgeVolumes: stack.PurgeVolumes, SshPrivateKey: stack.SSHPrivateKey, NetworkName: stack.NetworkName,
		})
	}
	operations, err := db.ListDesiredVolumeOperations(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired volume operations: %w", err)
	}
	for _, op := range operations {
		out.VolumeOperations = append(out.VolumeOperations, &paasv1.DesiredVolumeOperation{
			Id: op.ID, Kind: op.Kind, WorkloadId: op.WorkloadID, DockerVolume: db.DockerVolumeName(op.WorkloadID, op.Volume),
			File: op.File, Remote: op.Remote, DownloadUrl: op.DownloadURL, Sha256: op.SHA256, NewVolume: op.NewVolume,
		})
	}
	runs, err := db.ListDesiredJobRuns(ctx, pool, organizationID, nodeID)
	if err != nil {
		return out, fmt.Errorf("list desired job runs: %w", err)
	}
	out.JobRuns = &paasv1.DesiredJobRuns{}
	for _, run := range runs {
		out.JobRuns.Runs = append(out.JobRuns.Runs, &paasv1.DesiredJobRun{
			Id: run.ID, Attempt: run.Attempt, Started: run.Started, WorkloadId: run.WorkloadID, ProjectId: run.ProjectID,
			NetworkName: run.NetworkName, Image: run.Image, Command: run.Command, EnvVars: run.Environment,
			MemoryLimitMb: run.MemoryLimitMB, CpuShares: run.CPUShares, TimeoutSeconds: run.TimeoutSeconds,
		})
	}
	out.Fingerprint = fingerprintDesired(out)
	return out, nil
}

func wasmContentGeneration(fns []*paasv1.DesiredWasmFunction) int64 {
	h := sha256.New()
	for _, fn := range fns {
		fmt.Fprintf(h, "%s|%s|%s|%d|%d\n", fn.GetId(), fn.GetImageRef(), fn.GetName(), fn.GetFuelLimit(), fn.GetMemoryLimitMb())
	}
	sum := h.Sum(nil)
	var n int64
	for i := 0; i < 8; i++ {
		n = (n << 8) | int64(sum[i])
	}
	if n < 0 {
		n = -n
	}
	if n == 0 {
		n = 1
	}
	return n
}

func fingerprintDesired(snap desiredSnapshot) string {
	h := sha256.New()
	fmt.Fprintf(h, "agent:%s\n", snap.AgentVersion)
	type wlKey struct {
		id  string
		gen int64
		act string
		img string
		// Only of the apps that stop without visits.
		idle string
	}
	wls := make([]wlKey, 0, len(snap.Workloads))
	for _, w := range snap.Workloads {
		idle := ""
		if w.GetIdleSeconds() > 0 {
			idle = fmt.Sprintf(":idle:%d:%d", w.GetIdleSeconds(), w.GetWake())
		}
		wls = append(wls, wlKey{w.GetId(), w.GetDesiredGeneration(), w.GetAction(), w.GetImage(), idle})
	}
	sort.Slice(wls, func(i, j int) bool { return wls[i].id < wls[j].id })
	for _, w := range wls {
		fmt.Fprintf(h, "wl:%s:%d:%s:%s%s\n", w.id, w.gen, w.act, w.img, w.idle)
	}
	bids := make([]string, 0, len(snap.Builds))
	for _, b := range snap.Builds {
		bids = append(bids, fmt.Sprintf("%s:%s:%s", b.GetId(), b.GetImageTag(), b.GetGitRef()))
	}
	sort.Strings(bids)
	for _, b := range bids {
		fmt.Fprintf(h, "build:%s\n", b)
	}
	if snap.Edge != nil {
		fmt.Fprintf(h, "edge:%d:%d\n", snap.Edge.GetGeneration(), len(snap.Edge.GetRoutes()))
	}
	if snap.Network != nil {
		fmt.Fprintf(h, "net:%d\n", snap.Network.GetGeneration())
	}
	if snap.Wasm != nil {
		fmt.Fprintf(h, "wasm:%d:%d\n", snap.Wasm.GetGeneration(), len(snap.Wasm.GetFunctions()))
	}
	mdb := make([]string, 0, len(snap.ManagedDatabases))
	for _, d := range snap.ManagedDatabases {
		mdb = append(mdb, fmt.Sprintf("%s:%s:%s:%s:%v:%s:%d:%d", d.GetId(), d.GetAction(), d.GetImage(), d.GetOperationId(), d.GetDeleteBackupFiles(),
			d.GetReplication().GetRole(), d.GetReplication().GetGeneration(), d.GetMemoryLimitMb()))
	}
	sort.Strings(mdb)
	for _, d := range mdb {
		fmt.Fprintf(h, "mdb:%s\n", d)
	}
	stacks := make([]string, 0, len(snap.ComposeStacks))
	for _, s := range snap.ComposeStacks {
		stacks = append(stacks, fmt.Sprintf("%s:%d:%s", s.GetId(), s.GetGeneration(), s.GetAction()))
	}
	sort.Strings(stacks)
	for _, s := range stacks {
		fmt.Fprintf(h, "compose:%s\n", s)
	}
	// In the order of the query.
	for _, op := range snap.VolumeOperations {
		fmt.Fprintf(h, "volume:%s:%s\n", op.GetId(), op.GetKind())
	}
	for _, run := range snap.JobRuns.GetRuns() {
		fmt.Fprintf(h, "job:%s:%d\n", run.GetId(), run.GetAttempt())
	}
	return hex.EncodeToString(h.Sum(nil))
}

// waitForDesiredChange blocks until fingerprint != known, hub notifies, ctx cancels, or timeout.
// pollEvery is a safety net for multi-replica CPs that miss in-process Notify.
func waitForDesiredChange(
	ctx context.Context,
	pool *pgxpool.Pool,
	organizationID, nodeID, knownFingerprint string,
	timeout time.Duration,
	notify <-chan struct{},
	pollEvery time.Duration,
) (desiredSnapshot, bool /*changed*/, bool /*timedOut*/, error) {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()

	load := func() (desiredSnapshot, error) {
		version := ""
		if node, err := db.GetNode(ctx, pool, organizationID, nodeID); err == nil {
			version = node.DesiredAgentVersion
		}
		return loadDesiredSnapshot(ctx, pool, organizationID, nodeID, version)
	}

	snap, err := load()
	if err != nil {
		return snap, false, false, err
	}
	if knownFingerprint == "" || snap.Fingerprint != knownFingerprint {
		return snap, true, false, nil
	}

	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return snap, false, true, nil
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return snap, false, false, ctx.Err()
		case <-notify:
			timer.Stop()
		case <-ticker.C:
			timer.Stop()
		case <-timer.C:
			snap, err = load()
			if err != nil {
				return snap, false, false, err
			}
			if snap.Fingerprint != knownFingerprint {
				return snap, true, false, nil
			}
			return snap, false, true, nil
		}
		snap, err = load()
		if err != nil {
			return snap, false, false, err
		}
		if snap.Fingerprint != knownFingerprint {
			return snap, true, false, nil
		}
	}
}
