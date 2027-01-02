package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func snapshotToProto(item db.SandboxSnapshot) *paasv1.SandboxSnapshot {
	return &paasv1.SandboxSnapshot{
		Id: item.ID, ProjectId: item.ProjectID, Name: item.Name, SandboxId: item.SandboxID, NodeName: item.NodeName, Memory: item.Memory,
		State: item.State, Message: item.Message, SizeBytes: item.SizeBytes, Tier: item.Tier, Cpu: item.CPU, MemoryMb: item.MemoryMB, DiskMb: item.DiskMB,
		NodeNames: item.Nodes, Outside: item.Outside, ExpiresAt: item.ExpiresAt.Unix(), CreatedAt: item.CreatedAt.Unix(),
	}
}

// sandboxCopyTime is what the node has to make a copy. A large disk is copied block by block when its file system
// cannot share them.
const sandboxCopyTime = 15 * time.Minute

// copySandbox makes a copy and waits for it.
func (service SandboxService) copySandbox(ctx context.Context, org string, item db.Sandbox, name string, memory, internal bool, seconds int32) (db.SandboxSnapshot, error) {
	return service.makeCopy(ctx, org, item, memory, func() (db.SandboxSnapshot, error) {
		return db.AddSandboxSnapshot(ctx, service.pool, org, item, name, memory, internal, seconds)
	})
}

func (service SandboxService) makeCopy(ctx context.Context, org string, item db.Sandbox, memory bool, add func() (db.SandboxSnapshot, error)) (db.SandboxSnapshot, error) {
	if err := enforceProjectQuota(ctx, service.pool, org, item.ProjectID, db.QuotaDelta{AdditionalDiskGB: 1}); err != nil {
		return db.SandboxSnapshot{}, err
	}
	made, err := add()
	if err != nil {
		return made, err
	}
	// Who asked can go away: the copy goes on.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sandboxCopyTime)
	defer cancel()
	// The node removes what is not in its list, so the list has it before the copy starts.
	tellSandboxNode(ctx, service.pool, org, item.NodeID)
	bytes, failure := func() (int64, error) {
		stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "copy", Snapshot: made.ID, Memory: memory})
		if err != nil {
			return 0, err
		}
		defer stream.Close()
		text, _, err := sandboxOutput(ctx, stream, 4096)
		if err == nil {
			_, err = stream.Outcome(ctx)
		}
		var copied struct{ Bytes int64 }
		if err == nil {
			err = json.Unmarshal(text, &copied)
		}
		return copied.Bytes, err
	}()
	reason := ""
	if failure != nil {
		reason = failure.Error()
	}
	made, err = db.EndSandboxSnapshot(context.WithoutCancel(ctx), service.pool, org, made.ID, bytes, reason)
	if failure != nil {
		return made, db.SandboxProblemf(db.SandboxStart, "the sandbox %s could not be copied: %s", item.Name, reason)
	}
	return made, err
}

func (service SandboxService) SnapshotSandbox(ctx context.Context, request *paasv1.SnapshotSandboxRequest) (*paasv1.SnapshotSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	if request.GetOutside() {
		if err := db.CheckSandboxStore(ctx, service.pool, org); err != nil {
			return nil, sandboxError("copy a sandbox", err)
		}
	}
	item, err := db.GetSandbox(ctx, service.pool, org, request.GetId())
	var made db.SandboxSnapshot
	if err == nil {
		made, err = service.copySandbox(ctx, org, item, request.GetName(), request.GetMemory(), false, request.GetTtlSeconds())
	}
	if err != nil {
		return nil, sandboxError("copy a sandbox", err)
	}
	if request.GetOutside() {
		if err := service.storeSnapshot(ctx, org, made); err != nil {
			return nil, sandboxError("keep a copy outside", db.SandboxProblemf(db.SandboxStart, "the copy %s is only on its node, and it could not be sent outside: %v", made.Name, err))
		}
		made.Outside = true
	}
	service.audit(ctx, identity, "copied", item, map[string]string{"copy": made.Name, "memory": fmt.Sprint(made.Memory)})
	return &paasv1.SnapshotSandboxResponse{SnapshotId: made.ID, Snapshot: snapshotToProto(made)}, nil
}

func (service SandboxService) ListSandboxSnapshots(ctx context.Context, request *paasv1.ListSandboxSnapshotsRequest) (*paasv1.ListSandboxSnapshotsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxSnapshots(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the copies", err)
	}
	out := &paasv1.ListSandboxSnapshotsResponse{}
	for _, item := range items {
		out.Snapshots = append(out.Snapshots, snapshotToProto(item))
	}
	return out, nil
}

func (service SandboxService) DeleteSandboxSnapshot(ctx context.Context, request *paasv1.DeleteSandboxSnapshotRequest) (*paasv1.DeleteSandboxSnapshotResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	gone, err := db.DeleteSandboxSnapshot(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("delete a copy", err)
	}
	service.audit(ctx, identity, "copy_deleted", db.Sandbox{ID: gone.SandboxID, Name: gone.Name, ProjectID: gone.ProjectID}, nil)
	tellSandboxNode(ctx, service.pool, identity.OrganizationID, gone.NodeID) // The others, with their next list.
	return &paasv1.DeleteSandboxSnapshotResponse{}, nil
}

// sizeOfSnapshot completes what a sandbox from a copy did not say: it is like the one that was copied.
func (service SandboxService) sizeOfSnapshot(ctx context.Context, org string, asked db.Sandbox) (db.Sandbox, error) {
	if asked.SnapshotID == "" {
		return asked, nil
	}
	from, err := db.GetSandboxSnapshot(ctx, service.pool, org, asked.SnapshotID)
	if err != nil {
		return asked, err
	}
	for _, it := range []struct {
		value *int32
		same  int32
	}{{&asked.CPU, from.CPU}, {&asked.MemoryMB, from.MemoryMB}, {&asked.DiskMB, from.DiskMB}} {
		if *it.value == 0 {
			*it.value = it.same
		}
	}
	if asked.Isolation == "" {
		asked.Isolation = map[string]string{
			db.SandboxTierMicroVM: db.SandboxRequireMicroVM, db.SandboxTierGVisor: db.SandboxRequireGVisor, db.SandboxTierContainer: db.SandboxAllowContainer,
		}[from.Tier]
	}
	env := maps.Clone(from.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, asked.Env)
	asked.Env, asked.Template = env, from.Template
	return asked, nil
}

func (service SandboxService) PauseSandbox(ctx context.Context, request *paasv1.PauseSandboxRequest) (*paasv1.PauseSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err == nil && item.NodeID != "" && item.Tier != db.SandboxTierMicroVM {
		err = db.SandboxProblemf(db.SandboxUnsupported, "only a sandbox in a micro-VM can be paused with its programs: stop it, and its files stay")
	}
	if err != nil {
		return nil, sandboxError("pause a sandbox", err)
	}
	paused, err := service.move(ctx, request.GetId(), db.SandboxPausing, db.SandboxPaused)
	if err == nil && paused.GetState() == paasv1.SandboxState_SANDBOX_STATE_RUNNING {
		err = sandboxError("pause a sandbox", db.SandboxProblemf(db.SandboxStart, "it could not be paused, and it goes on: %s", paused.GetStateMessage()))
	}
	if err != nil {
		return nil, err
	}
	return &paasv1.PauseSandboxResponse{Sandbox: paused}, nil
}

const maxForks = 10

func (service SandboxService) ForkSandbox(ctx context.Context, request *paasv1.ForkSandboxRequest) (*paasv1.ForkSandboxResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org, count := identity.OrganizationID, int(max(request.GetCount(), 1))
	if count > maxForks || request.GetCount() < 0 {
		return nil, sandboxError("fork a sandbox", db.SandboxProblemf(db.SandboxInvalid, "count has to be between 1 and %d", maxForks))
	}
	item, err := db.GetSandbox(ctx, service.pool, org, request.GetId())
	if err != nil {
		return nil, sandboxError("fork a sandbox", err)
	}
	// Before the copy: all of them fit, or nothing happens.
	if err := enforceProjectQuota(ctx, service.pool, org, item.ProjectID, db.QuotaDelta{
		AdditionalCPU: item.CPU * int32(count), AdditionalMemoryMB: int64(item.MemoryMB) * int64(count), AdditionalSandboxes: int32(count),
	}); err != nil {
		return nil, err
	}
	made, err := db.SandboxSnapshot{}, error(nil)
	if request.GetCheckpointId() != "" {
		made, err = db.CheckpointOf(ctx, service.pool, org, item, request.GetCheckpointId())
	} else {
		made, err = service.copySandbox(ctx, org, item, "fork of "+item.ID, !request.GetFilesOnly(), true, 0)
	}
	if err != nil {
		return nil, sandboxError("fork a sandbox", err)
	}
	defer func() {
		if made.Checkpoint {
			return // It stays.
		}
		ctx := context.WithoutCancel(ctx)
		if _, err := db.DeleteSandboxSnapshot(ctx, service.pool, org, made.ID); err != nil {
			slog.Warn("the copy of a fork stays for a while", "copy", made.ID, "error", err) // EndOldSnapshots.
		}
		tellSandboxNode(ctx, service.pool, org, made.NodeID)
	}()
	name := request.GetName()
	if name == "" {
		name = item.Name
	}
	forks, problems := make([]db.Sandbox, count), make([]error, count)
	var all sync.WaitGroup
	for i := range count {
		all.Go(func() {
			forks[i], problems[i] = service.create(ctx, identity, db.Sandbox{
				ProjectID: item.ProjectID, Name: fmt.Sprintf("%s-%d", name, i+1), TTLSeconds: request.GetTtlSeconds(), SnapshotID: made.ID,
				EgressMode: item.EgressMode, EgressAllow: item.EgressAllow, IdleSeconds: item.IdleSeconds, IdleAction: item.IdleAction, Isolation: item.Isolation,
				ModelID: item.ModelID, Record: item.Record, Git: item.Git,
			}, nil)
		})
	}
	all.Wait()
	out := &paasv1.ForkSandboxResponse{}
	for i, problem := range problems {
		if problem != nil {
			service.undoForks(ctx, identity, forks, problems)
			return nil, problem
		}
		out.Sandboxes = append(out.Sandboxes, sandboxToProto(forks[i]))
	}
	return out, nil
}

// undoForks leaves nothing when one of them could not start: who asked for five does not look for three.
func (service SandboxService) undoForks(ctx context.Context, identity auth.SessionIdentity, forks []db.Sandbox, problems []error) {
	for i, fork := range forks {
		if problems[i] == nil {
			if err := service.destroy(context.WithoutCancel(ctx), identity.OrganizationID, fork.ID); err != nil {
				slog.Warn("destroy a fork", "sandbox_id", fork.ID, "error", err)
			}
		}
	}
}
